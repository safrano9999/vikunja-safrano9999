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
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCP_PowermoveVault(t *testing.T) {
	c := newAllScopesMCPClient(t)
	require.Contains(t, c.toolNames(), "powermove_vault")
	require.Len(t, findActions(t, c, map[string]any{"action": "powermove_vault"}), 1)
	assert.NotContains(t, newMCPClientOn(t, c.e, mcpOnlyToken).toolNames(), "powermove_vault")
	var attachment map[string]any
	payload := []byte("%PDF-1.7\nprivate letter")
	toolResultJSON(t, c.callTool("powermove_vault", map[string]any{

		"action":    "upload",
		"task":      1,
		"file_name": "letter.pdf",
		"mime_type": "application/pdf",
		"base64":    base64.StdEncoding.EncodeToString(payload),
	}), &attachment)
	require.NotEmpty(t, attachment["id"])
	var downloaded map[string]any
	args := map[string]any{
		"action":        "download",
		"task":          1,
		"attachment_id": attachment["id"],
		"length":        7,
	}
	var catalogChunk map[string]any
	toolResultJSON(t, c.callTool("do_action", map[string]any{
		"action":    "powermove_vault",
		"arguments": args,
	}), &catalogChunk)
	assert.Equal(t, base64.StdEncoding.EncodeToString(payload[:7]), catalogChunk["base64"])
	result := []byte{}
	for range 10 {
		toolResultJSON(t, c.callTool("powermove_vault", args), &downloaded)
		chunk, err := base64.StdEncoding.DecodeString(downloaded["base64"].(string))
		require.NoError(t, err)
		result = append(result, chunk...)
		if downloaded["next_offset"] == nil {
			break
		}
		args["offset"] = downloaded["next_offset"]
	}
	assert.Equal(t, payload, result)
	assert.Equal(t, "letter.pdf", downloaded["file_name"])
	assert.Contains(t, downloaded["mime_type"], "application/pdf")
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "1"), 0700))
	t.Setenv("VIKUNJA_POWERMOVE_VAULT_PATH", root)
	args["offset"] = 0
	args["save_path"] = "saved.pdf"
	toolResultJSON(t, c.callTool("powermove_vault", args), &downloaded)
	saved, err := os.ReadFile(filepath.Join(root, "1", "saved.pdf"))
	require.NoError(t, err)
	assert.Equal(t, payload, saved)
	assert.Equal(t, true, c.callTool("powermove_vault", args)["isError"])
	args["save_path"] = "../../escape.pdf"
	assert.Equal(t, true, c.callTool("powermove_vault", args)["isError"])
	delete(args, "save_path")
	args["attachment_id"] = 999999
	missing := c.callTool("powermove_vault", args)
	assert.Equal(t, true, missing["isError"])
	assert.Contains(t, toolResultText(t, missing), "404")
	args["task"] = 13
	args["attachment_id"] = attachment["id"]
	denied := c.callTool("powermove_vault", args)
	assert.Equal(t, true, denied["isError"])
	assert.Contains(t, toolResultText(t, denied), "403")
	assert.NotContains(t, toolResultText(t, denied), base64.StdEncoding.EncodeToString(payload))
	invalid := c.callTool("powermove_vault", map[string]any{
		"action":    "upload",
		"task":      1,
		"file_name": "bad.txt",
		"base64":    "not base64!",
	})
	assert.Equal(t, true, invalid["isError"])
	assert.Contains(t, toolResultText(t, invalid), "400")
	t.Setenv("VIKUNJA_POWERMOVE_VAULT_MAX_FILE_MB", "1")
	oversized := c.callTool("powermove_vault", map[string]any{

		"action": "upload",

		"task": 1,

		"file_name": "large.txt",

		"base64": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x",
			(1<<20)+1))),
	})
	assert.Equal(t, true, oversized["isError"])
	assert.Contains(t, toolResultText(t, oversized), "413")

}
