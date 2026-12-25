# Prints the files that say where a repository's AI-DLC work is, each as
# "::file <bytes> <path>" and its content. Prints nothing without any work.
[ -d aidlc ] || exit 0
one() { [ -f "$1" ] && [ "$(wc -c < "$1")" -le 1000000 ] || return 0; printf '::file %d %s\n' "$(wc -c < "$1")" "$1"; cat "$1"; }
space=$(cat aidlc/active-space 2>/dev/null); space=${space:-default}
dir="aidlc/spaces/$space/intents"
# New work is only listed once a person has agreed its plan. Until then the
# request is a question, newer than the list. Its marker outlives the answer.
asked=$(ls -t aidlc/.aidlc-engine/sessions/*.plan-question 2>/dev/null | head -1)
if [ -n "$asked" ] && { [ ! -f "$dir/intents.json" ] || [ "$asked" -nt "$dir/intents.json" ]; }; then
  id=$(cat "$asked")
  case "$id" in ''|*[!A-Za-z0-9-]*) ;; *) one "aidlc/.aidlc-engine/sessions/questions/$id.json";; esac
fi
one "$dir/intents.json"
one "$dir/active-intent"
for state in "$dir"/*/aidlc-state.md; do
  [ -f "$state" ] || continue
  one "$state"
  record=${state%/aidlc-state.md}
  stage=$(sed -n 's/^- \*\*Current Stage\*\*: *//p' "$state" | head -1)
  case "$stage" in ''|*[!a-z0-9-]*) continue;; esac
  find "$record" -type f -path "*/$stage/*.md" | sort | while IFS= read -r f; do one "$f"; done
done
