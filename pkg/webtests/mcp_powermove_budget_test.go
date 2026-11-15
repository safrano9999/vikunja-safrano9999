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
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCP_PowermoveBudgetTraversal(t *testing.T) {
	t.Setenv("VIKUNJA_POWERMOVE_BUDGET_MAX_RESPONSE_BYTES", "2200")
	c := newMCPClient(t, mcpFullToken)
	args := map[string]any{
		"filter":   "project_id = 1",
		"sort_by":  []string{"id"},
		"order_by": []string{"asc"},
		"per_page": 5,
	}
	ids := map[float64]bool{}
	total := 0
	sawTruncated := false
	ended := false
	for range 40 {
		response := c.callTool("tasks_list", args)
		encoded, err := json.Marshal(response)
		require.NoError(t, err)
		require.LessOrEqual(t, len(encoded)+256, 2200)
		var out map[string]any
		toolResultJSON(t, response, &out)
		total = int(out["total"].(float64))
		for _, value := range out["items"].([]any) {
			task := value.(map[string]any)
			id := task["id"].(float64)
			require.False(t, ids[id], "duplicate task %v", id)
			ids[id] = true
			assert.Contains(t, task, "link")
			assert.NotContains(t, task, "description")
		}
		sawTruncated = sawTruncated || out["truncated"] == true
		if out["next_arguments"] == nil {
			ended = true
			break
		}
		args = out["next_arguments"].(map[string]any)
	}
	assert.True(t, ended)
	assert.True(t, sawTruncated)
	assert.Len(t, ids, total)
}

func TestMCP_PowermoveBudgetExplicitFields(t *testing.T) {
	c := newMCPClient(t, mcpFullToken)
	var out map[string]any
	toolResultJSON(t, c.callTool("tasks_list", map[string]any{
		"filter": "id = 1",
		"fields": []string{"description"},
	}), &out)
	item := out["items"].([]any)[0].(map[string]any)
	assert.Equal(t, "Lorem Ipsum", item["description"])
	assert.NotContains(t, item, "title")
	assert.Equal(t, "/tasks/1", item["link"])
}
