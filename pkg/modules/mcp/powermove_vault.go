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

package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/modules/auth"
)

func powermoveVaultLimit() int64 {
	mb, err := strconv.ParseInt(os.Getenv("VIKUNJA_POWERMOVE_VAULT_MAX_FILE_MB"), 10, 64)
	if err != nil || mb < 1 || mb > 256 {
		mb = 2
	}
	return mb << 20
}

func powermoveVaultRequestLimit() int64 {
	// Account for base64 and the tool envelope; preserve the normal 4 MiB ceiling.
	return max(maxRequestBytes, (powermoveVaultLimit()+2)/3*4+(1<<20))
}

func init() {
	powermoveRegistrars = append(powermoveRegistrars, func(m *Module, set *toolset) {
		set.addPowermoveTool("powermove_vault", "Upload or download task attachments using remote base64 content. Upload requires file_name and base64 or a server staging file_path; mime_type is accepted, while Vikunja detects the stored MIME from bytes. Downloads return metadata and base64 chunks (default 4096 bytes); repeat with next_offset until null. Optional file_path/save_path are relative to the configured vault staging directory for the authenticated user. Enforces VIKUNJA_POWERMOVE_VAULT_MAX_FILE_MB and existing attachment permissions.", `{
   "type":"object","additionalProperties":false,"required":["action","task"],
   "properties":{
    "action":{"type":"string","enum":["upload","download"]},
    "task":{"type":"integer","minimum":1},
    "file_name":{"type":"string","minLength":1},
    "base64":{"type":"string"},
    "mime_type":{"type":"string"},
    "file_path":{"type":"string","minLength":1},
    "attachment_id":{"type":"integer","minimum":1},
    "save_path":{"type":"string","minLength":1},
    "offset":{"type":"integer","minimum":0,"default":0},
    "length":{"type":"integer","minimum":1,"maximum":4096,"default":4096}
   },
   "oneOf":[
    {"properties":{"action":{"const":"upload"}},"required":["file_name"],"oneOf":[{"required":["base64"],"not":{"required":["file_path"]}},{"required":["file_path"],"not":{"required":["base64"]}}]},
    {"properties":{"action":{"const":"download"}},"required":["attachment_id"]}
   ]
  }`, []powermoveAction{

			{
				name:       "upload",
				operations: []string{"task-attachments-upload"},
				handler:    m.powermoveVaultUpload,
			},

			{
				name:       "download",
				operations: []string{"task-attachments-download"},
				handler:    m.powermoveVaultDownload,
			},
		})
	})
}

type powermoveVaultInput struct {
	Task         int64  `json:"task"`
	FileName     string `json:"file_name"`
	Base64       string `json:"base64"`
	MimeType     string `json:"mime_type"`
	FilePath     string `json:"file_path"`
	AttachmentID int64  `json:"attachment_id"`
	SavePath     string `json:"save_path"`
	Offset       int64  `json:"offset"`
	Length       int64  `json:"length"`
}

func powermoveVaultArgs(args map[string]json.RawMessage) (in powermoveVaultInput, err error) {
	in.Length = 4096
	raw, err := json.Marshal(args)
	if err != nil {
		return in, err
	}
	err = json.Unmarshal(raw, &in)
	return in, err
}

func powermoveVaultRoot(ctx context.Context) (*os.Root, error) {
	base := os.Getenv("VIKUNJA_POWERMOVE_VAULT_PATH")
	if base == "" {
		return nil, fmt.Errorf("403 Forbidden: server file paths require VIKUNJA_POWERMOVE_VAULT_PATH")
	}
	caller, err := auth.GetAuthFromContext(ctx)
	if err != nil {
		return nil, powermoveDomainError(err)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, fmt.Errorf("503 Service Unavailable: vault staging directory is unavailable")
	}
	defer root.Close()
	userRoot, err := root.OpenRoot(strconv.FormatInt(caller.GetID(), 10))
	if err != nil {
		return nil, fmt.Errorf("403 Forbidden: no vault staging directory for this user")
	}
	return userRoot, nil
}

func (m *Module) powermoveVaultUpload(ctx context.Context, args map[string]json.RawMessage) (any, error) {
	in, err := powermoveVaultArgs(args)
	if err != nil {
		return nil, err
	}
	if in.FileName == "." || in.FileName == ".." || filepath.Base(in.FileName) != in.FileName || strings.ContainsAny(in.FileName, "\\\r\n") {
		return nil, fmt.Errorf("400 Bad Request: file_name must be a filename without directories")
	}
	limit := powermoveVaultLimit()
	var data []byte
	if in.FilePath != "" {
		root, err := powermoveVaultRoot(ctx)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		file, err := root.Open(in.FilePath)
		if err != nil {
			return nil, fmt.Errorf("400 Bad Request: cannot open staging file")
		}
		defer file.Close()
		stat, err := file.Stat()
		if err != nil || !stat.Mode().IsRegular() {
			return nil, fmt.Errorf("400 Bad Request: staging path must be a regular file")
		}
		data, err = io.ReadAll(io.LimitReader(file, limit+1))
		if err != nil {
			return nil, fmt.Errorf("400 Bad Request: cannot read staging file")
		}
	} else {
		if int64(len(in.Base64)) > (limit+2)/3*4 {
			return nil, fmt.Errorf("413 Payload Too Large: encoded attachment exceeds powermove_vault file limit")
		}
		data, err = base64.StdEncoding.Strict().DecodeString(in.Base64)
		if err != nil {
			return nil, fmt.Errorf("400 Bad Request: invalid base64 attachment")
		}
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("413 Payload Too Large: attachment exceeds powermove_vault limit of %d bytes", limit)
	}
	contentType := in.MimeType
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	if _, _, err := mime.ParseMediaType(contentType); err != nil || strings.ContainsAny(contentType, "\r\n") {
		return nil, fmt.Errorf("400 Bad Request: invalid mime_type")
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{
		"name":     "files",
		"filename": in.FileName,
	}))
	header.Set("Content-Type", contentType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(data); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	rec, err := m.powermoveRequest(ctx, "task-attachments-upload", map[string]json.RawMessage{"task": args["task"]}, &body, writer.FormDataContentType())
	if err != nil {
		return nil, err
	}
	result, err := parseResponse(rec)
	if err != nil {
		return nil, err
	}
	envelope, ok := result.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("500 Internal Server Error: invalid upload response")
	}
	successes, _ := envelope["success"].([]any)
	if len(successes) != 1 {
		detail, marshalErr := json.Marshal(envelope["errors"])
		if marshalErr != nil {
			return nil, marshalErr
		}
		return nil, fmt.Errorf("400 Bad Request: attachment upload failed: %s", detail)
	}
	return successes[0], nil
}

func (m *Module) powermoveVaultDownload(ctx context.Context, args map[string]json.RawMessage) (any, error) {
	in, err := powermoveVaultArgs(args)
	if err != nil {
		return nil, err
	}
	caller, err := auth.GetAuthFromContext(ctx)
	if err != nil {
		return nil, powermoveDomainError(err)
	}
	file, err := models.GetTaskAttachmentForDownload(caller, in.Task, in.AttachmentID)
	if err != nil {
		return nil, powermoveDomainError(err)
	}
	defer file.File.Close()
	if file.Size > uint64(powermoveVaultLimit()) {
		return nil, fmt.Errorf("413 Payload Too Large: attachment exceeds powermove_vault file limit")
	}
	result := map[string]any{
		"attachment_id": in.AttachmentID,
		"task":          in.Task,
		"file_name":     file.Name,
		"size":          file.Size,
		"mime_type":     file.Mime,
	}
	if in.SavePath != "" {
		if in.Offset != 0 {
			return nil, fmt.Errorf("400 Bad Request: save_path cannot be combined with offset")
		}
		root, err := powermoveVaultRoot(ctx)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		output, err := root.OpenFile(in.SavePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return nil, fmt.Errorf("400 Bad Request: save_path must be a new file within the user staging directory")
		}
		n, copyErr := io.Copy(output, io.LimitReader(file.File, powermoveVaultLimit()+1))
		closeErr := output.Close()
		if copyErr != nil || closeErr != nil || uint64(n) != file.Size {
			_ = root.Remove(in.SavePath)
			return nil, fmt.Errorf("500 Internal Server Error: incomplete attachment download")
		}
		result["save_path"] = in.SavePath
		return result, nil
	}
	if in.Offset < 0 || uint64(in.Offset) > file.Size {
		return nil, fmt.Errorf("416 Range Not Satisfiable: offset exceeds attachment size")
	}
	if _, err := io.CopyN(io.Discard, file.File, in.Offset); err != nil {
		return nil, fmt.Errorf("500 Internal Server Error: attachment is shorter than its metadata")
	}
	data, err := io.ReadAll(io.LimitReader(file.File, in.Length))
	if err != nil {
		return nil, fmt.Errorf("500 Internal Server Error: cannot read attachment")
	}
	next := in.Offset + int64(len(data))
	if len(data) == 0 && uint64(next) < file.Size {
		return nil, fmt.Errorf("500 Internal Server Error: attachment is shorter than its metadata")
	}
	result["base64"] = base64.StdEncoding.EncodeToString(data)
	result["offset"] = in.Offset
	result["returned_bytes"] = len(data)
	result["next_offset"] = nil
	if uint64(next) < file.Size {
		result["next_offset"] = next
	}
	return result, nil
}
