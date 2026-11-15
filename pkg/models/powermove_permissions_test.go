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

package models

import (
	"testing"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/user"
	"code.vikunja.io/api/pkg/web"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPowermovePermissions(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	s := db.NewSession()
	defer s.Close()
	owner := &user.User{ID: 1}
	p := &Powermove{
		Name:      "Personal",
		Selection: PowermoveSelection{Filter: "id = 25"},
	}
	can, err := p.CanCreate(s, owner)
	require.NoError(t, err)
	require.True(t, can)
	require.NoError(t, p.Create(s, owner))
	for _, auth := range []web.Auth{owner, &user.User{ID: 2}, &LinkSharing{ID: 1, ProjectID: 1}} {
		allowed := auth == owner
		read, _, readErr := (&Powermove{ID: p.ID}).CanRead(s, auth)
		update, updateErr := (&Powermove{ID: p.ID}).CanUpdate(s, auth)
		remove, removeErr := (&Powermove{ID: p.ID}).CanDelete(s, auth)
		assert.Equal(t, allowed, read)
		assert.Equal(t, allowed, update)
		assert.Equal(t, allowed, remove)
		if allowed {
			require.NoError(t, readErr)
			require.NoError(t, updateErr)
			require.NoError(t, removeErr)
		}
	}
	can, err = p.CanCreate(s, &LinkSharing{
		ID:        1,
		ProjectID: 1,
	})
	require.NoError(t, err)
	assert.False(t, can)
	members, err := p.Members(s, owner)
	require.NoError(t, err)
	require.Len(t, members, 1)
	assert.Equal(t, int64(25), members[0].ID, "existing inherited project permission applies")
}
