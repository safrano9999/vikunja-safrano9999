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
	"fmt"
	"slices"
	"testing"

	"code.vikunja.io/api/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func powermoveCall(t *testing.T, c *mcpClient, args map[string]any) models.Powermove {
	t.Helper()
	var p models.Powermove
	toolResultJSON(t, c.callTool("powermove_lists", args), &p)
	return p
}

func powermoveControl(t *testing.T, c *mcpClient, p *models.Powermove, action string, extra map[string]any) models.PowermoveCursor {
	t.Helper()
	args := map[string]any{
		"action":  action,
		"id":      p.ID,
		"version": p.Version,
	}
	for key, value := range extra {
		args[key] = value
	}
	var state models.PowermoveCursor
	toolResultJSON(t, c.callTool("powermove_lists", args), &state)
	require.NotNil(t, state.Powermove)
	*p = *state.Powermove
	return state
}

func powermoveMembers(t *testing.T, c *mcpClient, id int64) []int64 {
	t.Helper()
	var page struct {
		Items []int64 `json:"items"`
	}
	toolResultJSON(t, c.callTool("powermove_lists", map[string]any{
		"action":   "members",
		"id":       id,
		"per_page": 1000,
	}), &page)
	return page.Items
}

func powermoveNewTask(t *testing.T, c *mcpClient, priority int, done bool) models.Task {
	t.Helper()
	var task models.Task
	toolResultJSON(t, c.callTool("tasks_create", map[string]any{
		"project":  1,
		"title":    "Powermove live test",
		"priority": priority,
		"done":     done,
	}), &task)
	return task
}

func TestMCP_PowermoveListsDefault(t *testing.T) {
	assert.NotContains(t, newMCPClient(t, mcpOnlyToken).toolNames(), "powermove_lists")
	c := newAllScopesMCPClient(t)
	count := 0
	for _, tool := range c.listTools() {
		if tool["name"] == "powermove_lists" {
			count++
		}
	}
	require.Equal(t, 1, count)
	require.Len(t, findActions(t, c, map[string]any{"action": "powermove_lists"}), 1)
	assert.NotContains(t, c.toolNames(), "powermove")
	p := powermoveCall(t, c, map[string]any{"action": "default"})
	again := powermoveCall(t, c, map[string]any{"action": "default"})
	require.Equal(t, p.ID, again.ID)
	require.True(t, p.IsDefault)
	ids := powermoveMembers(t, c, p.ID)
	require.NotEmpty(t, ids)
	assert.True(t, slices.IsSorted(ids))
	assert.Contains(t, ids, int64(25), "team-inherited readable task")
	for _, id := range []int64{34, 35, 36, 51} {
		assert.NotContains(t, ids, id)
	}
	for _, action := range []string{"shuffle", "include", "exclude", "sort", "delete"} {
		result := c.callTool("powermove_lists", map[string]any{
			"action":   action,
			"id":       p.ID,
			"version":  p.Version,
			"task_ids": []int{1},
		})
		assert.Equal(t, true, result["isError"])
		assert.Contains(t, toolResultText(t, result), "403")
	}
	last := powermoveNewTask(t, c, 1, false)
	state := powermoveControl(t, c, &p, "set", map[string]any{"task_id": last.ID})
	require.Equal(t, last.ID, state.Task.ID)
	done := powermoveNewTask(t, c, 1, true)
	next := powermoveNewTask(t, c, 1, false)
	state = powermoveControl(t, c, &p, "advance", nil)
	require.Equal(t, next.ID, state.Task.ID, "new task discovered live; completed ID skipped")
	assert.NotEqual(t, done.ID, state.Task.ID)
	state = powermoveControl(t, c, &p, "advance", nil)
	require.True(t, state.RoundCompleted)
	assert.Equal(t, "Round complete", state.Message)
	assert.Equal(t, ids[0], state.Task.ID)
	stale := c.callTool("powermove_lists", map[string]any{
		"action":  "advance",
		"id":      p.ID,
		"version": 1,
	})
	assert.Equal(t, true, stale["isError"])
	assert.Contains(t, toolResultText(t, stale), "409")
	var read models.Task
	toolResultJSON(t, c.callTool("tasks_read", map[string]any{"task": next.ID}), &read)
	assert.False(t, read.Done, "GO does not complete tasks")
	assert.Equal(t, next.Title, read.Title)
}

func TestMCP_PowermoveListsCustom(t *testing.T) {
	c := newAllScopesMCPClient(t)
	a := powermoveNewTask(t, c, 1, false)
	b := powermoveNewTask(t, c, 3, false)
	d := powermoveNewTask(t, c, 2, false)
	selection := map[string]any{
		"project_id": 1,
		"filter":     fmt.Sprintf("id >= %d", a.ID),
	}
	p := powermoveCall(t, c, map[string]any{
		"action":    "create",
		"name":      "Custom",
		"selection": selection,
	})
	require.Equal(t, []int64{
		a.ID,
		b.ID,
		d.ID,
	}, powermoveMembers(t, c, p.ID))
	powermoveControl(t, c, &p, "set", map[string]any{"task_id": b.ID})
	state := powermoveControl(t, c, &p, "sort", map[string]any{
		"sort_by":  []string{"priority"},
		"order_by": []string{"desc"},
	})
	assert.Equal(t, b.ID, state.Task.ID, "sorting preserves current task identity")
	require.Equal(t, []int64{
		b.ID,
		d.ID,
		a.ID,
	}, powermoveMembers(t, c, p.ID))
	state = powermoveControl(t, c, &p, "shuffle", nil)
	require.Equal(t, b.ID, state.Task.ID)
	shuffled := powermoveMembers(t, c, p.ID)
	powermoveControl(t, c, &p, "include", map[string]any{"task_ids": []int64{shuffled[0]}})
	powermoveControl(t, c, &p, "reset_override", map[string]any{"task_ids": []int64{shuffled[0]}})
	assert.Equal(t, shuffled, powermoveMembers(t, c, p.ID), "removing an override keeps the position of a filter match")
	powermoveControl(t, c, &p, "refresh", nil)
	assert.Equal(t, shuffled, powermoveMembers(t, c, p.ID))
	added := powermoveNewTask(t, c, 5, false)
	powermoveControl(t, c, &p, "refresh", nil)
	assert.Equal(t, append(slices.Clone(shuffled), added.ID), powermoveMembers(t, c, p.ID))
	powermoveControl(t, c, &p, "exclude", map[string]any{"task_ids": []int64{a.ID}})
	powermoveControl(t, c, &p, "include", map[string]any{"task_ids": []int64{
		a.ID,
		a.ID,
	}})
	assert.NotContains(t, powermoveMembers(t, c, p.ID), a.ID, "explicit exclusion wins until reset")
	powermoveControl(t, c, &p, "reset_override", map[string]any{"task_ids": []int64{a.ID}})
	assert.Contains(t, powermoveMembers(t, c, p.ID), a.ID)
	powermoveControl(t, c, &p, "include", map[string]any{"task_ids": []int64{
		1,
		1,
	}})
	ids := powermoveMembers(t, c, p.ID)
	assert.Len(t, slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return id != 1 }), 1)
	state = powermoveControl(t, c, &p, "exclude", map[string]any{"task_ids": []int64{b.ID}})
	assert.True(t, state.NeedsPosition)
	state = powermoveControl(t, c, &p, "advance", nil)
	assert.True(t, state.NeedsPosition)
	assert.Nil(t, state.Task)
	assert.Equal(t, b.ID, state.Powermove.CurrentTaskID)
	state = powermoveControl(t, c, &p, "set", map[string]any{"task_id": added.ID})
	require.Equal(t, added.ID, state.Task.ID)
	result := c.callTool("do_action", map[string]any{
		"action": "powermove_lists",
		"arguments": map[string]any{
			"action": "cursor",
			"id":     p.ID,
		},
	})
	toolResultJSON(t, result, &state)
	assert.Equal(t, added.ID, state.Task.ID)
	denied := c.callTool("powermove_lists", map[string]any{
		"action":   "include",
		"id":       p.ID,
		"version":  p.Version,
		"task_ids": []int64{34},
	})
	assert.Equal(t, true, denied["isError"])
	assert.NotContains(t, powermoveMembers(t, c, p.ID), int64(34))
}

func TestMCP_PowermoveListsArchivedAndDone(t *testing.T) {
	c := newAllScopesMCPClient(t)
	done := powermoveNewTask(t, c, 0, true)
	p := powermoveCall(t, c, map[string]any{
		"action": "create",
		"name":   "History",
		"selection": map[string]any{
			"include_done":     true,
			"include_archived": true,
			"filter":           fmt.Sprintf("id in 35,36,34,51,%d", done.ID),
		},
	})
	assert.ElementsMatch(t, []int64{
		35,
		36,
		done.ID,
	}, powermoveMembers(t, c, p.ID))
	powermoveControl(t, c, &p, "set", map[string]any{"task_id": int64(35)})
	state := powermoveControl(t, c, &p, "advance", nil)
	assert.Equal(t, int64(36), state.Task.ID)
	assert.NotEmpty(t, state.Task.Title, "GO hydrates the single current task after evaluating references")
	p = powermoveCall(t, c, map[string]any{
		"action":    "create",
		"name":      "No archived",
		"selection": map[string]any{"project_id": 21},
	})
	assert.Empty(t, powermoveMembers(t, c, p.ID))
}

func TestMCP_PowermoveListsResumesWithBudgetArguments(t *testing.T) {
	c := newAllScopesMCPClient(t)
	first := powermoveCall(t, c, map[string]any{"action": "create", "name": t.Name() + " first"})
	second := powermoveCall(t, c, map[string]any{"action": "create", "name": t.Name() + " second"})
	var page struct {
		Items []models.Powermove `json:"items"`
		Next  map[string]any     `json:"next_arguments"`
	}
	toolResultJSON(t, c.callTool("powermove_lists", map[string]any{"action": "list", "q": t.Name(), "per_page": 1}), &page)
	require.Len(t, page.Items, 1)
	assert.Equal(t, first.ID, page.Items[0].ID)
	require.Contains(t, page.Next, "powermove_offset")
	toolResultJSON(t, c.callTool("do_action", map[string]any{"action": "powermove_lists", "arguments": page.Next}), &page)
	require.Len(t, page.Items, 1)
	assert.Equal(t, second.ID, page.Items[0].ID)
	assert.Nil(t, page.Next)
}
