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
	"strings"
	"testing"
	"time"

	"code.vikunja.io/api/pkg/config"
	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/user"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const watchTool = "powermove_watchvikunja_scan"

type watchScanResponse struct {
	ScannedAt     time.Time `json:"scanned_at"`
	MatchedLabels []struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	} `json:"matched_labels"`
	Tasks []struct {
		TaskID     int64  `json:"task_id"`
		Title      string `json:"title"`
		ProjectID  int64  `json:"project_id"`
		URL        string `json:"url"`
		WatchItems []struct {
			Index   int      `json:"index"`
			Text    string   `json:"text"`
			Checked bool     `json:"checked"`
			Emails  []string `json:"emails"`
		} `json:"watch_items"`
	} `json:"tasks"`
	Totals struct {
		Tasks     int `json:"tasks"`
		OpenItems int `json:"open_watch_items"`
	} `json:"totals"`
}

func seedWatchScan(t *testing.T) {
	t.Helper()
	s := db.NewSession()
	defer s.Close()
	for id, title := range map[int64]string{
		1: "WatchVikunja-mail",
		2: "prefix-watchvikunja-suffix",
		6: "watchvikunja-private",
		7: "watchvikunja-unattached",
	} {
		_, err := s.ID(id).Cols("title").Update(&models.Label{Title: title})
		require.NoError(t, err)
	}
	for id, description := range map[int64]string{
		1:  "- [ ] normal\n- [x] 🦙 done@example.org\n- [ ] 🦙 open@example.org",
		2:  "- [ ] 🦙 exclude-completed@example.org",
		3:  "- [ ] No monitoring specification",
		4:  `<ul data-type="taskList"><li data-type="taskItem" data-checked="false"><p>Check 🦙 html@example.net</p></li></ul>`,
		13: "- [ ] 🦙 hidden@example.net",
		34: "- [ ] 🦙 private@example.net",
	} {
		_, err := s.ID(id).Cols("description").Update(&models.Task{Description: description})
		require.NoError(t, err)
	}
	for _, link := range []models.LabelTask{
		{
			TaskID:  1,
			LabelID: 1,
		},
		{
			TaskID:  1,
			LabelID: 2,
		},
		{
			TaskID:  2,
			LabelID: 1,
		},
		{
			TaskID:  3,
			LabelID: 2,
		},
		{
			TaskID:  4,
			LabelID: 1,
		},
		{
			TaskID:  13,
			LabelID: 1,
		},
	} {
		_, err := s.Insert(&link)
		require.NoError(t, err)
	}
	require.NoError(t, s.Commit())
}

func watchReadClient(t *testing.T, base *mcpClient, permissions models.APIPermissions) *mcpClient {
	t.Helper()
	s := db.NewSession()
	defer s.Close()
	owner, err := user.GetUserByID(s, 1)
	require.NoError(t, err)
	token := &models.APIToken{
		Title:          "Watchvikunja read-only verification",
		APIPermissions: permissions,
		ExpiresAt:      time.Now().Add(time.Hour),
	}
	require.NoError(t, token.Create(s, owner))
	require.NoError(t, s.Commit())
	return newMCPClientOn(t, base.e, token.Token)
}

func TestMCP_WatchvikunjaScan(t *testing.T) {
	c := newMCPClient(t, mcpFullToken)
	seedWatchScan(t)
	oldPageSize := config.ServiceMaxItemsPerPage.GetInt()
	config.ServiceMaxItemsPerPage.Set(2)
	t.Cleanup(func() { config.ServiceMaxItemsPerPage.Set(oldPageSize) })
	reader := watchReadClient(t, c, models.APIPermissions{
		"mcp":    {"access"},
		"labels": {"read_all"},
		"tasks":  {"read_all"},
	})
	require.Contains(t, reader.toolNames(), watchTool)
	assert.NotContains(t, reader.toolNames(), "vikunja_watchvikunja_scan")
	registered := 0
	for _, tool := range reader.listTools() {
		if tool["name"] == watchTool {
			registered++
			annotations := tool["annotations"].(map[string]any)
			assert.Equal(t, true, annotations["readOnlyHint"])
			assert.Equal(t, false, annotations["destructiveHint"])
			assert.Equal(t, false, annotations["openWorldHint"])
		}
	}
	assert.Equal(t, 1, registered, "the scanner must have one direct registration")
	oldName := reader.callTool("do_action", map[string]any{"action": "vikunja_watchvikunja_scan"})
	assert.Equal(t, true, oldName["isError"], "the old spelling must not remain as an alias")
	actions := findActions(t, reader, map[string]any{"action": watchTool})
	require.Len(t, actions, 1)
	assert.Equal(t, true, actions[0]["annotations"].(map[string]any)["readOnlyHint"])
	var before map[string]any
	toolResultJSON(t, c.callTool("tasks_read", map[string]any{"task": 1}), &before)
	var result watchScanResponse
	toolResultJSON(t, reader.callTool(watchTool, map[string]any{}), &result)
	require.Len(t, result.Tasks, 3)
	assert.Equal(t, 3, result.Totals.Tasks)
	assert.Equal(t, 2, result.Totals.OpenItems)
	assert.WithinDuration(t, time.Now(), result.ScannedAt, time.Minute)
	var labelIDs []int64
	for _, label := range result.MatchedLabels {
		labelIDs = append(labelIDs, label.ID)
	}
	assert.Equal(t, []int64{
		1,
		2,
		7,
	}, labelIDs)
	assert.EqualValues(t, 1, result.Tasks[0].TaskID)
	assert.Equal(t, strings.TrimRight(config.ServicePublicURL.GetString(), "/")+"/tasks/1", result.Tasks[0].URL)
	require.Len(t, result.Tasks[0].WatchItems, 1)
	assert.Equal(t, 2, result.Tasks[0].WatchItems[0].Index)
	assert.Equal(t, []string{"open@example.org"}, result.Tasks[0].WatchItems[0].Emails)
	assert.EqualValues(t, 3, result.Tasks[1].TaskID)
	assert.Empty(t, result.Tasks[1].WatchItems)
	assert.NotNil(t, result.Tasks[1].WatchItems)
	assert.EqualValues(t, 4, result.Tasks[2].TaskID)
	assert.Contains(t, result.Tasks[2].WatchItems[0].Text, "html@example.net")

	toolResultJSON(t, reader.callTool("do_action", map[string]any{
		"action": watchTool,
		"arguments": map[string]any{
			"include_checked": true,
			"task_id":         1,
			"project_id":      1,
		},
	}), &result)
	require.Len(t, result.Tasks, 1)
	require.Len(t, result.Tasks[0].WatchItems, 2)
	assert.Equal(t, 1, result.Tasks[0].WatchItems[0].Index)
	assert.True(t, result.Tasks[0].WatchItems[0].Checked)
	assert.Equal(t, 1, result.Totals.OpenItems)
	for _, args := range []map[string]any{
		{"task_id": 13},
		{"project_id": 2},
		{"task_id": 34},
		{
			"task_id":    1,
			"project_id": 2,
		},
		{
			"task_id":         2,
			"include_checked": true,
		},
	} {
		toolResultJSON(t, reader.callTool(watchTool, args), &result)
		assert.Empty(t, result.Tasks)
		assert.Zero(t, result.Totals.Tasks)
	}
	var after map[string]any
	toolResultJSON(t, c.callTool("tasks_read", map[string]any{"task": 1}), &after)
	assert.Equal(t, before, after, "scan must not alter the task, labels or subscription")
}

func TestMCP_WatchvikunjaScopesAndValidation(t *testing.T) {
	c := newMCPClient(t, mcpFullToken)
	for _, scopes := range []models.APIPermissions{
		{
			"mcp":            {"access"},
			"tasks":          {"read_all"},
			"projects_views": {"read_all"},
		},
		{
			"mcp":            {"access"},
			"labels":         {"read_all"},
			"projects_views": {"read_all"},
		},
	} {
		reader := watchReadClient(t, c, scopes)
		assert.NotContains(t, reader.toolNames(), watchTool)
		assert.Empty(t, findActions(t, reader, map[string]any{"action": watchTool}))
		result := reader.callTool("do_action", map[string]any{"action": watchTool})
		assert.Equal(t, true, result["isError"])
	}
	for _, args := range []map[string]any{
		{"project_id": 0},
		{"task_id": -1},
		{"include_checked": "true"},
		{"action": "write"},
	} {
		result := c.callTool(watchTool, args)
		assert.Equal(t, true, result["isError"])
	}
	var empty watchScanResponse
	toolResultJSON(t, c.callTool(watchTool, map[string]any{}), &empty)
	assert.Empty(t, empty.Tasks)
	assert.NotNil(t, empty.Tasks)
	assert.Empty(t, empty.MatchedLabels)
}

func TestMCP_WatchvikunjaRejectsOversizeWithoutPartialResult(t *testing.T) {
	t.Setenv("VIKUNJA_POWERMOVE_BUDGET_MAX_RESPONSE_BYTES", "1024")
	c := newMCPClient(t, mcpFullToken)
	seedWatchScan(t)
	result := c.callTool(watchTool, map[string]any{})
	assert.Equal(t, true, result["isError"])
	assert.Contains(t, toolResultText(t, result), "413")
	assert.NotContains(t, result, "structuredContent")
	assert.NotContains(t, toolResultText(t, result), "open@example.org")
}
