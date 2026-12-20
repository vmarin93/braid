package resolver

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const maxSnippetFileBytes = 5 << 20 // 5 MiB cap prevents OOM on oversized committed assets.

var (
	utf8BOM = []byte{0xEF, 0xBB, 0xBF}

	// ErrResolverNotInitialized indicates ReadSlice was called on a nil or zero-value FileResolver.
	ErrResolverNotInitialized = errors.New("file resolver is not initialized")
	// ErrInvalidLineRange indicates startLine < 1 or endLine < startLine.
	ErrInvalidLineRange = errors.New("invalid line range")
	// ErrLineOutOfRange indicates the requested line range exceeds the file's actual line count.
	ErrLineOutOfRange = errors.New("line range exceeds file length")
	// ErrNotRegularFile indicates the target path is a directory, FIFO, device, or socket.
	ErrNotRegularFile = errors.New("snippet path is not a regular file")
	// ErrBinaryFile indicates the target file contains NUL bytes or invalid UTF-8.
	ErrBinaryFile = errors.New("snippet file appears to be binary")
	// ErrFileTooLarge indicates the target file exceeds the maximum allowed snippet source size.
	ErrFileTooLarge = errors.New("snippet file exceeds maximum allowed size")
)

// SliceResult holds a validated, extracted excerpt from a repository source file.
type SliceResult struct {
	Path       string // Clean slash-normalized repo-relative path for display headers.
	Filename   string // Resolved base filename (e.g. "invoice.go") for syntax-highlighting detection.
	StartLine  int    // 1-based inclusive start line.
	EndLine    int    // 1-based inclusive end line.
	TotalLines int    // Total number of lines in the source file.
	Content    string // Extracted lines joined with "\n" (CRLF normalized, leading BOM stripped).
}

// FileResolver reads bounded line slices from regular UTF-8 text files confined to a single root directory.
type FileResolver struct {
	root    string // Canonicalized physical path of the repository root.
	absRoot string // Original absolute path (kept so absolute-path hints work under symlinked roots).
}

// NewFileResolver validates root and returns a FileResolver confined to that directory.
func NewFileResolver(root string) (*FileResolver, error) {
	realRoot, absRoot, err := resolveRoot(root)
	if err != nil {
		return nil, err
	}
	return &FileResolver{
		root:    realRoot,
		absRoot: absRoot,
	}, nil
}

// Root returns the canonicalized root directory this resolver is confined to.
func (r *FileResolver) Root() string {
	if r == nil {
		return ""
	}
	return r.root
}

// ReadSlice extracts 1-based inclusive lines [startLine, endLine] from relPath under r.root.
// It layers safeJoinResolved (rich path/hint errors) with os.OpenRoot (kernel-level confinement).
func (r *FileResolver) ReadSlice(relPath string, startLine, endLine int) (SliceResult, error) {
	if r == nil || strings.TrimSpace(r.root) == "" {
		return SliceResult{}, ErrResolverNotInitialized
	}
	if startLine < 1 {
		return SliceResult{}, fmt.Errorf("%w: start line %d must be >= 1", ErrInvalidLineRange, startLine)
	}
	if endLine < startLine {
		return SliceResult{}, fmt.Errorf("%w: end line %d is before start line %d", ErrInvalidLineRange, endLine, startLine)
	}

	resolvedPath, err := safeJoinResolved(r.root, r.absRoot, relPath)
	if err != nil {
		return SliceResult{}, err
	}

	openRel, err := filepath.Rel(r.root, resolvedPath)
	if err != nil {
		return SliceResult{}, fmt.Errorf("compute open path for %q: %w", relPath, err)
	}
	displayPath := filepath.ToSlash(openRel)

	data, err := readConfinedFile(r.root, openRel, displayPath)
	if err != nil {
		return SliceResult{}, err
	}

	content, totalLines := sliceLines(data, startLine, endLine)
	if totalLines == 0 {
		return SliceResult{}, fmt.Errorf("%w: %q is empty (0 lines)", ErrLineOutOfRange, displayPath)
	}
	if endLine > totalLines {
		return SliceResult{}, lineRangeError(displayPath, startLine, endLine, totalLines)
	}

	return SliceResult{
		Path:       displayPath,
		Filename:   filepath.Base(resolvedPath),
		StartLine:  startLine,
		EndLine:    endLine,
		TotalLines: totalLines,
		Content:    content,
	}, nil
}

func readConfinedFile(rootDir, openRel, displayPath string) ([]byte, error) {
	segs := splitPathSegments(openRel)
	if len(segs) == 0 {
		return nil, fmt.Errorf("%w: %q", ErrInvalidPath, displayPath)
	}

	curRoot, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, fmt.Errorf("open root %q: %w", rootDir, err)
	}
	defer func() { _ = curRoot.Close() }()

	// Walk intermediate directories through *os.Root handles so a concurrent swap
	// to an intra-root symlink (e.g. docs -> .git) cannot bypass .git confinement.
	for _, seg := range segs[:len(segs)-1] {
		if strings.EqualFold(seg, ".git") {
			return nil, fmt.Errorf("%w: %q accesses .git metadata", ErrPathEscapesRoot, displayPath)
		}
		dirInfo, lstatErr := curRoot.Lstat(seg)
		if lstatErr != nil {
			if errors.Is(lstatErr, os.ErrNotExist) {
				return nil, fmt.Errorf("snippet file %q not found: %w", displayPath, lstatErr)
			}
			return nil, fmt.Errorf("stat path component for %q: %w", displayPath, lstatErr)
		}
		if dirInfo.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: %q", ErrSymlinkNotAllowed, displayPath)
		}
		if !dirInfo.IsDir() {
			return nil, fmt.Errorf("%w: %q traverses through non-directory", ErrInvalidPath, displayPath)
		}

		nextRoot, openErr := curRoot.OpenRoot(seg)
		if openErr != nil {
			if errors.Is(openErr, os.ErrNotExist) {
				return nil, fmt.Errorf("snippet file %q not found: %w", displayPath, openErr)
			}
			return nil, fmt.Errorf("open directory component for %q: %w", displayPath, openErr)
		}

		nextInfo, statErr := nextRoot.Stat(".")
		if statErr != nil {
			_ = nextRoot.Close()
			return nil, fmt.Errorf("stat open directory component for %q: %w", displayPath, statErr)
		}
		if !os.SameFile(dirInfo, nextInfo) {
			_ = nextRoot.Close()
			return nil, fmt.Errorf("snippet path %q changed while opening", displayPath)
		}

		_ = curRoot.Close()
		curRoot = nextRoot
	}

	leaf := segs[len(segs)-1]
	if strings.EqualFold(leaf, ".git") {
		return nil, fmt.Errorf("%w: %q accesses .git metadata", ErrPathEscapesRoot, displayPath)
	}

	// Lstat before open so symlinks, FIFOs, sockets, directories, and device nodes are rejected
	// without following links, blocking, or triggering device driver open() side effects.
	preInfo, err := curRoot.Lstat(leaf)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("snippet file %q not found: %w", displayPath, err)
		}
		return nil, fmt.Errorf("stat snippet file %q: %w", displayPath, err)
	}
	if validErr := validateRegularFileInfo(preInfo, displayPath); validErr != nil {
		return nil, validErr
	}

	f, err := openConfinedNonBlocking(curRoot, leaf)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("snippet file %q not found: %w", displayPath, err)
		}
		return nil, fmt.Errorf("open snippet file %q: %w", displayPath, err)
	}
	defer func() { _ = f.Close() }()

	// Re-stat the opened file descriptor (fstat) and verify it is the exact file Lstat saw,
	// closing the TOCTOU window against swaps to a symlink, FIFO, or different target.
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat open snippet file %q: %w", displayPath, err)
	}
	if validErr := validateRegularFileInfo(info, displayPath); validErr != nil {
		return nil, validErr
	}
	if !os.SameFile(preInfo, info) {
		return nil, fmt.Errorf("snippet file %q changed while opening", displayPath)
	}

	// Cap bytes read even if the file grows between Stat and ReadAll.
	data, err := io.ReadAll(io.LimitReader(f, maxSnippetFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read snippet file %q: %w", displayPath, err)
	}
	if int64(len(data)) > maxSnippetFileBytes {
		return nil, fmt.Errorf("%w: %q exceeds %d bytes", ErrFileTooLarge, displayPath, maxSnippetFileBytes)
	}

	if bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("%w: %q contains NUL bytes", ErrBinaryFile, displayPath)
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%w: %q is not valid UTF-8 text", ErrBinaryFile, displayPath)
	}

	return data, nil
}

func validateRegularFileInfo(info os.FileInfo, displayPath string) error {
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %q", ErrSymlinkNotAllowed, displayPath)
	}
	if info.IsDir() {
		return fmt.Errorf("%w: %q is a directory", ErrNotRegularFile, displayPath)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %q has mode %s", ErrNotRegularFile, displayPath, info.Mode())
	}
	if info.Size() > maxSnippetFileBytes {
		return fmt.Errorf("%w: %q is %d bytes (limit %d bytes)", ErrFileTooLarge, displayPath, info.Size(), maxSnippetFileBytes)
	}
	return nil
}

// sliceLines scans data in one pass, counting total lines (matching editors and `wc -l`)
// and building only the requested 1-based inclusive range [startLine, endLine].
func sliceLines(data []byte, startLine, endLine int) (content string, totalLines int) {
	data = bytes.TrimPrefix(data, utf8BOM)
	if len(data) == 0 {
		return "", 0
	}
	// Trim a single trailing newline so "a\nb\n" has 2 lines, matching editors and wc -l.
	data = bytes.TrimSuffix(data, []byte("\n"))

	var out strings.Builder
	lineNum := 0
	pos := 0
	for {
		lineNum++
		idx := bytes.IndexByte(data[pos:], '\n')
		var line []byte
		if idx < 0 {
			line = data[pos:]
		} else {
			line = data[pos : pos+idx]
		}
		if lineNum >= startLine && lineNum <= endLine {
			if lineNum > startLine {
				out.WriteByte('\n')
			}
			out.Write(bytes.TrimSuffix(line, []byte("\r")))
		}
		if idx < 0 {
			break
		}
		pos += idx + 1
	}

	if endLine > lineNum {
		return "", lineNum
	}
	return out.String(), lineNum
}

func lineRangeError(displayPath string, startLine, endLine, totalLines int) error {
	unit := "lines"
	if totalLines == 1 {
		unit = "line"
	}
	if startLine == endLine {
		return fmt.Errorf("%w: requested line %d of %q, but file only has %d %s", ErrLineOutOfRange, startLine, displayPath, totalLines, unit)
	}
	return fmt.Errorf("%w: requested lines %d-%d of %q, but file only has %d %s", ErrLineOutOfRange, startLine, endLine, displayPath, totalLines, unit)
}
