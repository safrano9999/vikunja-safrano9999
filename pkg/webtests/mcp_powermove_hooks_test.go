// Vikunja is a to-do list application to facilitate your life.
// Copyright 2018-present Vikunja and contributors. All rights reserved.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package webtests

import (
	"testing"

	"code.vikunja.io/api/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCP_PowermoveHooks(t *testing.T) {
	models.RegisterEventForWebhook(&models.TaskUpdatedEvent{})
	assert.NotContains(t, newMCPClient(t, mcpOnlyToken).toolNames(), "powermove_hooks")
	c := newAllScopesMCPClient(t)
	require.Contains(t, c.toolNames(), "powermove_hooks")
	require.Len(t, findActions(t, c, map[string]any{"action": "powermove_hooks"}), 1)

	var events []string
	toolResultJSON(t, c.callTool("powermove_hooks", map[string]any{"action": "events"}), &events)
	require.Contains(t, events, "task.updated")

	var created map[string]any
	toolResultJSON(t, c.callTool("powermove_hooks", map[string]any{

		"action": "create",

		"project_id": 1,

		"target_url": "https://example.com/powermove",

		"events": []string{"task.updated"},

		"secret": "private-signing-secret",
	}), &created)
	require.NotEmpty(t, created["id"])
	assert.Empty(t, created["secret"])

	var updated map[string]any
	toolResultJSON(t, c.callTool("powermove_hooks", map[string]any{

		"action": "update",

		"project_id": 1,

		"webhook_id": created["id"],

		"target_url": "https://example.com/powermove-next",

		"secret": "rotated-secret",
	}), &updated)
	assert.Equal(t, "https://example.com/powermove-next", updated["target_url"])
	assert.Equal(t, created["events"], updated["events"])
	assert.Empty(t, updated["secret"])

	listed := c.callTool("powermove_hooks", map[string]any{
		"action":     "list",
		"project_id": 1,
	})
	assert.Contains(t, toolResultText(t, listed), "https://example.com/powermove-next")
	assert.NotContains(t, toolResultText(t, listed), "rotated-secret")
	for _, tc := range []struct {
		project int
		status  string
	}{

		{
			project: 2,
			status:  "403",
		},

		{
			project: 999999,
			status:  "404",
		},
	} {

		result := c.callTool("powermove_hooks",
			map[string]any{
				"action":     "list",
				"project_id": tc.project,
			})
		assert.Equal(t,
			true,
			result["isError"])
		assert.Contains(t,
			toolResultText(t,
				result),
			tc.status)
	}
	invalid := c.callTool("powermove_hooks", map[string]any{

		"action": "update",

		"project_id": 1,

		"webhook_id": created["id"],

		"target_url": "file:///etc/passwd",
	})
	assert.Equal(t, true, invalid["isError"])
	toolResultJSON(t, c.callTool("powermove_hooks", map[string]any{

		"action":     "delete",
		"project_id": 1,
		"webhook_id": created["id"],
	}), &updated)
	listed = c.callTool("powermove_hooks", map[string]any{
		"action":     "list",
		"project_id": 1,
	})
	assert.NotContains(t, toolResultText(t, listed), "https://example.com/powermove-next")
}
