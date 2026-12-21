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

func TestMCP_PowermoveScalpel(t *testing.T) {
	c := newMCPClient(t, mcpFullToken)
	require.Contains(t, c.toolNames(), "powermove_scalpel")
	require.Len(t, findActions(t, c, map[string]any{"action": "powermove_scalpel"}), 1)
	var before map[string]any
	toolResultJSON(t, c.callTool("tasks_read", map[string]any{"task": 1}), &before)
	args := map[string]any{
		"task":    1,
		"find":    "Lorem",
		"replace": "Updated",
		"dry_run": true,
	}
	var preview map[string]any
	toolResultJSON(t, c.callTool("powermove_scalpel", args), &preview)
	var catalogPreview map[string]any
	toolResultJSON(t, c.callTool("do_action", map[string]any{
		"action":    "powermove_scalpel",
		"arguments": args,
	}), &catalogPreview)
	assert.Equal(t, preview, catalogPreview)
	assert.Contains(t, preview["description"], "Updated")
	assert.InDelta(t, 1, preview["replacements"], 0.001)
	assert.NotEmpty(t, preview["diff"])
	var after map[string]any
	toolResultJSON(t, c.callTool("tasks_read", map[string]any{"task": 1}), &after)
	assert.Equal(t, before["description"], after["description"])
	args["dry_run"] = false
	toolResultJSON(t, c.callTool("powermove_scalpel", args), &preview)
	toolResultJSON(t, c.callTool("tasks_read", map[string]any{"task": 1}), &after)
	assert.Equal(t, preview["description"], after["description"])
	for _, key := range []string{
		"title",
		"done",
		"project_id",
		"priority",
		"due_date",
		"labels",
		"assignees",
		"reminders",
	} {

		assert.Equal(t,
			before[key],
			after[key],
			key)
	}
	retried := c.callTool("powermove_scalpel", args)
	assert.Equal(t, true, retried["isError"])
	assert.Contains(t, toolResultText(t, retried), "409")
	assert.Contains(t, toolResultText(t, retried), "found 0")
	args["task"] = 999999
	missing := c.callTool("powermove_scalpel", args)
	assert.Equal(t, true, missing["isError"])
	assert.Contains(t, toolResultText(t, missing), "404")
	args["task"] = 13
	denied := c.callTool("powermove_scalpel", args)
	assert.Equal(t, true, denied["isError"])
	assert.Contains(t, toolResultText(t, denied), "403")
	assert.NotContains(t, newMCPClientOn(t, c.e, mcpOnlyToken).toolNames(), "powermove_scalpel")

}
