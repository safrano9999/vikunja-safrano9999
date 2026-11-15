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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCP_PowermoveFollow(t *testing.T) {
	assert.NotContains(t, newMCPClient(t, mcpOnlyToken).toolNames(), "powermove_follow")
	c := newAllScopesMCPClient(t)
	require.Contains(t, c.toolNames(), "powermove_follow")
	require.Len(t, findActions(t, c, map[string]any{"action": "powermove_follow"}), 1)
	var task map[string]any
	toolResultJSON(t, c.callTool("tasks_create", map[string]any{
		"project": 1,
		"title":   "Follow test",
	}), &task)
	args := map[string]any{
		"action":    "create",
		"entity":    "task",
		"entity_id": task["id"],
	}
	var subscription map[string]any
	already := c.callTool("powermove_follow", args)
	assert.Equal(t, true, already["isError"])
	assert.Contains(t, toolResultText(t, already), "412")
	args["action"] = "delete"
	toolResultJSON(t, c.callTool("powermove_follow", args), &subscription)
	args["action"] = "create"
	toolResultJSON(t, c.callTool("powermove_follow", args), &subscription)
	assert.Equal(t, task["id"], subscription["entity_id"])
	args["action"] = "delete"
	toolResultJSON(t, c.callTool("powermove_follow", args), &subscription)
	args["action"] = "create"
	toolResultJSON(t, c.callTool("powermove_follow", args), &subscription)
	args["entity"] = "project"
	args["entity_id"] = 2
	denied := c.callTool("powermove_follow", args)
	assert.Equal(t, true, denied["isError"])
	assert.Contains(t, toolResultText(t, denied), "403")
	args["entity_id"] = 999999
	missing := c.callTool("powermove_follow", args)
	assert.Equal(t, true, missing["isError"])
	assert.Contains(t, toolResultText(t, missing), "404")
}
