# Personal agent preferences (example)

<!--
Copy to AI_PERSONAL_RULES.local.md (gitignored) and adapt. CLAUDE.md imports it; ai-rules.md gives it
priority 2 — above project rules, below the explicit instruction of the current task — but ONLY for how the
agent talks and reports to you. Project conventions (code style, architecture, git workflow) stay in the
shared rules; do not override them here.
-->

## Conversation

- Reply in <Ukrainian | English | …>; code, comments and commits stay in the project language.
- Lead with the answer or the result; details after.
- Short status updates during long tasks: what is being done and why.

## Reporting

- End a task with: what changed (files), how it was verified, what is left or risky.
- Show screenshots / command output that prove a visual or behavioural change when available.

## Working style

- Ask before starting work that takes more than <30 minutes> or touches more than <10> files.
- Prefer <one PR per task · stacked PRs>.
