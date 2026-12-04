#!/usr/bin/env bash
# Agent e2e: Claude Code headless must load the bigbang plugin (skill + MCP server),
# use the tools and answer with a bigbang.rs link and a price in RSD.
#
# Needs: claude (logged in or ANTHROPIC_API_KEY), jq, bin/bigbang (mise run build).
# Costs money: at most $0.50 per prompt (--max-budget-usd).
#
# Env:
#   AGENT_MODEL  model id (default claude-sonnet-5-5)
#   AGENT_ONLY   run only the prompt with this number (1-3), for local checks
#
# Never use --bare here: it skips plugin MCP servers.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$ROOT/agent-e2e"
MODEL="${AGENT_MODEL:-claude-sonnet-5-5}"
MCP_PREFIX="mcp__plugin_bigbang_bigbang__"

export PATH="$ROOT/bin:$PATH"
command -v bigbang >/dev/null || { echo "bigbang is not on PATH: run 'mise run build'" >&2; exit 2; }
command -v claude >/dev/null || { echo "claude is not on PATH" >&2; exit 2; }
command -v jq >/dev/null || { echo "jq is not on PATH" >&2; exit 2; }

ALLOWED="Skill,Bash(bigbang *)"
for tool in search categories facets browse product compare; do
  ALLOWED+=",${MCP_PREFIX}${tool}"
done

PROMPTS=(
  "/bigbang:search najjeftiniji laptop sa 16GB RAM"
  "Compare the two cheapest RTX 5070 graphics cards on bigbang.rs"
  "Is iPhone 17 256GB in stock at Big Bang and what does it cost?"
)

mkdir -p "$OUT"
# Run claude outside the repository so only the plugin (via --plugin-dir) is loaded,
# not project-level settings of the checkout.
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
failed=0

# check <n> <file>: print one line per assertion, return 1 if any failed.
check() {
  local n="$1" file="$2" bad=0
  assert() { # assert <description> <jq filter that prints true or false>
    local desc="$1" filter="$2" ok
    ok="$(jq -s -r "$filter" "$file" 2>/dev/null || echo false)"
    if [[ "$ok" == "true" ]]; then
      echo "  ok    $desc"
    else
      echo "  FAIL  $desc"
      bad=1
    fi
  }
  assert "init: plugin bigbang loaded" \
    '[.[] | select(.type=="system" and .subtype=="init")] | first | any(.plugins[]?; .name=="bigbang")'
  assert "init: no plugin errors" \
    '[.[] | select(.type=="system" and .subtype=="init")] | first | ((.plugin_errors // []) | length) == 0'
  assert "init: skill bigbang:search listed" \
    '[.[] | select(.type=="system" and .subtype=="init")] | first | any(.skills[]?; . == "bigbang:search")'
  assert "init: MCP server bigbang connected" \
    '[.[] | select(.type=="system" and .subtype=="init")] | first | any(.mcp_servers[]?; .name=="plugin:bigbang:bigbang" and .status=="connected")'
  assert "init: no MCP server errors" \
    '[.[] | select(.type=="system" and .subtype=="init")] | first | ((.mcp_server_errors // []) | length) == 0'
  assert "a bigbang tool was used (Skill, MCP or Bash bigbang)" \
    '[.[] | select(.type=="assistant") | .message.content[]? | select(.type=="tool_use")
      | select(.name=="Skill" or (.name|startswith("'"$MCP_PREFIX"'")) or (.name=="Bash" and ((.input.command // "") | test("^\\s*bigbang\\b"))))] | length > 0'
  assert "result is not an error" \
    '[.[] | select(.type=="result")] | last | (.is_error == false and .subtype == "success" and .terminal_reason == "completed")'
  assert "answer has a bigbang.rs/ link" \
    '[.[] | select(.type=="result")] | last | (.result // "") | contains("bigbang.rs/")'
  assert "answer has RSD" \
    '[.[] | select(.type=="result")] | last | (.result // "") | contains("RSD")'
  echo "  info  $(jq -s -r '[.[] | select(.type=="result")] | last
      | "turns=\(.num_turns) cost_usd=\(.total_cost_usd) subtype=\(.subtype)"' "$file" 2>/dev/null || echo "no result event")"
  echo "  info  tools: $(jq -s -r '[.[] | select(.type=="assistant") | .message.content[]? | select(.type=="tool_use")
      | if .name=="Bash" then "Bash(" + ((.input.command // "") | .[0:50]) + ")" else .name end] | join(", ")' "$file" 2>/dev/null)"
  return "$bad"
}

for i in "${!PROMPTS[@]}"; do
  n=$((i + 1))
  if [[ -n "${AGENT_ONLY:-}" && "$AGENT_ONLY" != "$n" ]]; then continue; fi
  prompt="${PROMPTS[$i]}"
  file="$OUT/run-$n.jsonl"
  echo "== prompt $n: $prompt"
  # A non-zero exit of claude (budget, max turns) is reported by the assertions.
  (cd "$WORK" && claude -p "$prompt" \
    --plugin-dir "$ROOT" \
    --model "$MODEL" \
    --allowedTools "$ALLOWED" \
    --permission-mode dontAsk \
    --max-turns 12 \
    --max-budget-usd 0.50 \
    --output-format stream-json --verbose \
    < /dev/null > "$file" 2> "$OUT/run-$n.stderr") || echo "  note  claude exited with code $?"
  if ! check "$n" "$file"; then
    failed=$((failed + 1))
  fi
done

echo
if ((failed > 0)); then
  echo "agent e2e: $failed prompt(s) failed. See $OUT/run-*.jsonl"
  exit 1
fi
echo "agent e2e: all prompts passed"
