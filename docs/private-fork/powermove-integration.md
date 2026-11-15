# Native Powermove MCP integration

Native extensions declare their actions and the v2 operations each action requires.
A tool is visible only if at least one action is authorized, and each call checks
all scopes for the selected action. Direct tools and the find_action/do_action
catalog use the same handlers. Loopback calls retain the original bearer token,
request context and the v2 model permission checks. Internal model errors are
translated without exposing implementation details.

This is the shared foundation for the separate Powermove feature PRs. Existing
REST-derived tool names and behavior are retained here.
