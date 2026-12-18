# Braid Local Eval Harness — Verified `agy` Telemetry Contract

Verified locally against **`agy` CLI v1.5.31** so `evals/runner.go` (Unit 6) parses real wire formats without guessing.

---

## 1. Relevant Headless CLI Flags (`agy --help`)

| Flag | Purpose in Eval Harness |
| :--- | :--- |
| `-p` / `--print` | Run a single non-interactive prompt and exit. |
| `--output-format` | `text` (default), `json` (single summary object), or `stream-json` (NDJSON event stream). |
| `--model` | Pin model ID from `agy models` (e.g. `gemini-4-neon-high`, `gemini-4-hydrogen-high`). |
| `--effort` | Reasoning effort: `none\|low\|medium\|high\|xhigh\|max`. |
| `--disable-slash-commands` | Disable slash command & skill expansion in print mode (used for **Baseline** isolation). |
| `--mode` | Execution mode: `accept-edits`, `auto`, or `plan`. |
| `--dangerously-skip-permissions` | Auto-approve tool permissions in isolated temp eval directories. |
| `--print-timeout` | Safety wall-clock timeout (e.g. `5m`; default `0s` = unlimited). |

---

## 2. `--output-format json` (Single Summary Object)

**Probe command:**
```bash
agy -p "Reply with ok" --output-format json
```

**Captured output:**
```json
{
  "conversation_id": "83a02736-a618-4e96-b924-054bd512debb",
  "status": "SUCCESS",
  "response": "ok\n",
  "duration_seconds": 3.352247292,
  "num_turns": 1,
  "usage": {
    "input_tokens": 12422,
    "output_tokens": 21,
    "thinking_tokens": 19,
    "cache_read_tokens": 0,
    "total_tokens": 12443
  }
}
```

---

## 3. `--output-format stream-json` (NDJSON Event Stream)

Emits one JSON object per line with a top-level `"event"` discriminator.

### Observed Event Types

| `"event"` | Payload Key | Key Fields |
| :--- | :--- | :--- |
| `"init"` | `init` | `cwd`, `tools[]`, `permission_mode` (+ top-level `conversation_id`) |
| `"step_update"` | `step_update` | `conversation_id`, `step_index`, `state` (`"ACTIVE"` \| `"DONE"`), `step_type` (`"user_input"` \| `"agent_response"` \| `"tool"`), `text_delta?`, `duration_seconds?`, `usage?`, `tool_name?`, `tool_info?` |
| `"result"` | `result` | Same schema as `--output-format json`: `conversation_id`, `status`, `response`, `duration_seconds`, `num_turns`, `usage` |

### Probe A: Simple Text Turn
```bash
agy -p "Reply with ok" --output-format stream-json
```

```json
{"event":"init","conversation_id":"b563c365-7fb0-421c-b507-a160a7fa8f4c","init":{"cwd":"/path/to/braid","tools":["..."],"permission_mode":"request-review"}}
{"event":"step_update","step_update":{"conversation_id":"b563c365-7fb0-421c-b507-a160a7fa8f4c","step_index":0,"state":"DONE","step_type":"user_input"}}
{"event":"step_update","step_update":{"conversation_id":"b563c365-7fb0-421c-b507-a160a7fa8f4c","step_index":1,"state":"ACTIVE","step_type":"agent_response","text_delta":"ok"}}
{"event":"step_update","step_update":{"conversation_id":"b563c365-7fb0-421c-b507-a160a7fa8f4c","step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"\n","duration_seconds":1.7750080929999998,"usage":{"input_tokens":12423,"output_tokens":22,"thinking_tokens":20,"cache_read_tokens":0,"total_tokens":12445}}}
{"event":"result","result":{"conversation_id":"b563c365-7fb0-421c-b507-a160a7fa8f4c","status":"SUCCESS","response":"ok\n","duration_seconds":1.853641304,"num_turns":1,"usage":{"input_tokens":12423,"output_tokens":22,"thinking_tokens":20,"cache_read_tokens":0,"total_tokens":12445}}}
```

### Probe B: Multi-Step Tool Call & Prompt Cache Hit
```bash
agy -p "Read go.mod and reply with only the module path" --output-format stream-json --mode auto
```

```json
{"event":"init","conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","init":{"cwd":"/path/to/braid","tools":["..."],"permission_mode":"request-review"}}
{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":0,"state":"DONE","step_type":"user_input"}}
{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":1,"state":"DONE","step_type":"agent_response","duration_seconds":2.442757469,"usage":{"input_tokens":12425,"output_tokens":91,"thinking_tokens":59,"cache_read_tokens":0,"total_tokens":12516}}}
{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"Path":"/path/to/braid/go.mod"}}}}
{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":2,"state":"DONE","step_type":"tool","tool_name":"read_file","duration_seconds":0.140646643,"tool_info":{"name":"read_file","parameters":{"Path":"/path/to/braid/go.mod"},"output":"3 lines, 44 bytes"}}}
{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":3,"state":"ACTIVE","step_type":"agent_response","text_delta":"github.com/vmarin93/brai"}}
{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":3,"state":"DONE","step_type":"agent_response","text_delta":"d\n","duration_seconds":2.130746111,"usage":{"input_tokens":2347,"output_tokens":66,"thinking_tokens":54,"cache_read_tokens":10228,"total_tokens":2413}}}
{"event":"result","result":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","status":"SUCCESS","response":"github.com/vmarin93/braid\n","duration_seconds":4.75354008,"num_turns":1,"usage":{"input_tokens":14772,"output_tokens":157,"thinking_tokens":113,"cache_read_tokens":10228,"total_tokens":14929}}}
```

---

## 4. Verified Token Accounting & Parser Rules (for Unit 6)

Observed directly from Probe B (`step 1` + `step 3` → `result.usage`):

* **`result.usage` is already aggregated** across all `agent_response` steps in the run (`12425 + 2347 = 14772` input, `91 + 66 = 157` output, `59 + 54 = 113` thinking, `0 + 10228 = 10228` cache read). Do **not** sum per-step usage on top of `result.usage`.
* **`thinking_tokens` is a subset of `output_tokens`:** `output_tokens` (157) includes `thinking_tokens` (113). Non-thinking output (visible text + tool-call arguments) is `output_tokens - thinking_tokens` (44).
* **`cache_read_tokens` is separate from `input_tokens` and `total_tokens`:** `total_tokens == input_tokens + output_tokens` (`14772 + 157 = 14929`), while `cache_read_tokens` (10228) is reported alongside it. For honest end-to-end token reporting, track `input_tokens`, `cache_read_tokens`, `thinking_tokens`, `output_tokens`, and `total_tokens` explicitly.
* **Counting tool calls & `braid build` retries:** Each tool invocation emits an `"ACTIVE"` and a `"DONE"` `step_update` with `step_type == "tool"`. Count only `state == "DONE"` so calls are not double-counted, and inspect `tool_name` + `tool_info.parameters` (e.g. `run_command` invoking `braid build`) to measure retries.
