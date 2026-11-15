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
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"code.vikunja.io/api/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHumaPowermovesCRUDAndConcurrency(t *testing.T) {
	e, err := setupTestEnv()
	require.NoError(t, err)
	token := humaTokenFor(t, &testuser1)
	other := humaTokenFor(t, &testuser2)
	rec := humaRequest(t, e, http.MethodPost, "/api/v2/powermoves", `{"name":"Owned","selection":{"filter":"id = 1"}}`, token, "")
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var p models.Powermove
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &p))
	path := fmt.Sprintf("/api/v2/powermoves/%d", p.ID)
	rec = humaRequest(t, e, http.MethodGet, path, "", token, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"max_permission":2`)
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("If-None-Match", rec.Header().Get("ETag"))
	conditional := httptest.NewRecorder()
	e.ServeHTTP(conditional, request)
	assert.Equal(t, http.StatusNotModified, conditional.Code)
	for _, test := range []struct{ method, suffix, body string }{
		{http.MethodGet, "", ""},
		{http.MethodGet, "/members", ""},
		{http.MethodGet, "/cursor", ""},
		{http.MethodPut, "", `{"name":"Stolen","version":1,"selection":{}}`},
		{http.MethodPost, "/control", `{"action":"advance","version":1}`},
		{http.MethodDelete, "?version=1", ""},
	} {
		rec = humaRequest(t, e, test.method, path+test.suffix, test.body, other, "")
		assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	}
	rec = humaRequest(t, e, http.MethodGet, "/api/v2/powermoves", "", other, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "Owned")
	rec = humaRequest(t, e, http.MethodPatch, path, `{"name":"Renamed","version":1}`, token, "application/merge-patch+json")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &p))
	assert.Equal(t, int64(2), p.Version)
	rec = humaRequest(t, e, http.MethodPut, path, `{"name":"Lost update","version":1,"selection":{}}`, token, "")
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	rec = humaRequest(t, e, http.MethodDelete, path+"?version=1", "", token, "")
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	rec = humaRequest(t, e, http.MethodGet, path, "", token, "")
	assert.Contains(t, rec.Body.String(), "Renamed")
	assert.NotContains(t, rec.Body.String(), "Lost update")
	rec = humaRequest(t, e, http.MethodPost, path+"/control", `{"action":"set","version":2,"task_id":34}`, token, "")
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	rec = humaRequest(t, e, http.MethodDelete, path+"?version=2", "", token, "")
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = humaRequest(t, e, http.MethodGet, path, "", token, "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
	rec = humaRequest(t, e, http.MethodGet, "/api/v2/tasks/1", "", token, "")
	assert.Equal(t, http.StatusOK, rec.Code, "deleting a Powermove must not delete its tasks")
}
