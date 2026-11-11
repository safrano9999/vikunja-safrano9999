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
	"os"
	"path/filepath"
	"testing"

	"code.vikunja.io/api/pkg/config"
	"code.vikunja.io/api/pkg/routes"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCP_PowermoveLifecycle(t *testing.T) {
	for _, mode := range []string{"0", "1"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			persistent := filepath.Join(root, "persistent")
			temporary := filepath.Join(root, "temporary")
			config.PowermoveEphemeral.Set(mode)
			config.PowermovePath.Set(persistent)
			config.PowermoveTemporaryPath.Set(temporary)
			t.Cleanup(config.ResetForTests)
			c := newMCPClient(t, mcpFullToken)
			t.Cleanup(func() { require.NoError(t, routes.ShutdownMCP()) })
			require.Contains(t, c.toolNames(), "powermove")
			denied := newMCPClientOn(t, c.e, mcpProjectsReadToken)
			assert.NotContains(t, denied.toolNames(), "powermove")
			checkpoint := map[string]any{
				"rule_version": 1,
				"rules":        "review one task at a time",
				"approvals":    "read only",
				"outcome":      "",
			}
			var result struct {
				Run struct {
					ID        string `json:"id"`
					Revision  int64  `json:"revision"`
					Cursor    int    `json:"cursor"`
					Ephemeral bool   `json:"ephemeral"`
				} `json:"run"`
				CurrentTask map[string]any `json:"current_task"`
			}
			toolResultJSON(t, c.callTool("powermove", map[string]any{
				"action":     "start",
				"scope":      "approved fixture tasks",
				"task_ids":   []int64{1, 2},
				"checkpoint": checkpoint,
			}), &result)
			id := result.Run.ID
			assert.Equal(t, mode == "1", result.Run.Ephemeral)
			assert.InDelta(t, 1, result.CurrentTask["id"], 0.001)
			require.NotContains(t, c.callTool("tasks_update", map[string]any{
				"task":  1,
				"title": "explicit user-approved change",
			}), "isError")
			var task map[string]any
			toolResultJSON(t, c.callTool("tasks_read", map[string]any{"task": 1}), &task)
			assert.Equal(t, "explicit user-approved change", task["title"])
			assert.Equal(t, true, c.callTool("powermove", map[string]any{
				"action":   "advance",
				"id":       id,
				"revision": 1,
			})["isError"])
			toolResultJSON(t, c.callTool("powermove", map[string]any{
				"action":   "advance",
				"id":       id,
				"revision": 1,
				"go":       true,
			}), &result)
			assert.Equal(t, 1, result.Run.Cursor)
			assert.Equal(t, int64(2), result.Run.Revision)
			assert.InDelta(t, 2, result.CurrentTask["id"], 0.001)
			assert.Equal(t, true, c.callTool("powermove", map[string]any{
				"action":   "advance",
				"id":       id,
				"revision": 1,
				"go":       true,
			})["isError"])
			if mode == "1" {
				_, err := os.Stat(persistent)
				require.True(t, os.IsNotExist(err), "ephemeral state must never touch persistent storage")
			}
			require.NotContains(t, c.callTool("powermove", map[string]any{
				"action":   "end",
				"id":       id,
				"revision": 2,
			}), "isError")
			assert.Equal(t, true, c.callTool("powermove", map[string]any{
				"action": "read",
				"id":     id,
			})["isError"])
		})
	}
}
