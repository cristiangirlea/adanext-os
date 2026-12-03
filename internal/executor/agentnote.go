package executor

import "strings"

// agentNote ends a writing attempt's prompt: the agent would otherwise spend
// its turns on commits and check runs that Ada does itself.
const agentNote = "Ada runs this task's checks and commits your changes after you finish, so do not commit, push or run the checks yourself."

// enginePrompt is the prompt sent to the engine. A readonly attempt writes
// nothing, so it gets the task's text unchanged.
func enginePrompt(prompt, mode string) string {
	if mode == "readonly" {
		return prompt
	}
	return strings.TrimRight(prompt, "\n") + "\n\n" + agentNote
}
