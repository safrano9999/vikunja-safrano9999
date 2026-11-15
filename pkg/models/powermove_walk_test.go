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
	"slices"
	"testing"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/notifications"
	"code.vikunja.io/api/pkg/user"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"xorm.io/builder"
	"xorm.io/xorm"
)

func powermoveTestIDs(t *testing.T, p *Powermove, s *xorm.Session, u *user.User) []int64 {
	t.Helper()
	tasks, err := p.Members(s, u)
	require.NoError(t, err)
	ids := make([]int64, len(tasks))
	for i, task := range tasks {
		ids[i] = task.ID
	}
	return ids
}

func TestPowermoveLiveViewAndMissingPosition(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	s := db.NewSession()
	defer s.Close()
	u := &user.User{ID: 1}
	_, err := s.Where(builder.Eq{"project_view_id": 1}).Delete(&TaskPosition{})
	require.NoError(t, err)
	for i, id := range []int64{4, 1, 3} {
		_, err = s.Insert(&TaskPosition{
			TaskID:        id,
			ProjectViewID: 1,
			Position:      float64(10 * (i + 1)),
		})
		require.NoError(t, err)
	}
	p := &Powermove{
		Name: "View",
		Selection: PowermoveSelection{
			ProjectID: 1,
			ViewID:    1,
			Filter:    "id in 1,3,4",
		},
	}
	require.NoError(t, p.Create(s, u))
	require.Equal(t, []int64{
		4,
		1,
		3,
	}, powermoveTestIDs(t, p, s, u))
	_, err = p.Control(s, u, &PowermoveControl{
		Action:  "set",
		Version: p.Version,
		TaskID:  4,
	})
	require.NoError(t, err)
	state, err := p.Control(s, u, &PowermoveControl{
		Action:  "advance",
		Version: p.Version,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), state.Task.ID)
	// A view edit between GO calls changes live membership without rewriting the Powermove definition.
	_, err = s.ID(1).Cols("filter").Update(&ProjectView{Filter: &TaskCollection{Filter: "id != 1"}})
	require.NoError(t, err)
	state, err = p.Control(s, u, &PowermoveControl{
		Action:  "advance",
		Version: p.Version,
	})
	require.NoError(t, err)
	assert.True(t, state.NeedsPosition)
	assert.Nil(t, state.Task)
	assert.Equal(t, int64(1), p.CurrentTaskID)
	positions := []*TaskPosition{}
	require.NoError(t, s.Where(builder.Eq{"project_view_id": 1}).OrderBy("position").Find(&positions))
	require.Len(t, positions, 3)
	assert.Equal(t, []float64{
		10,
		20,
		30,
	}, []float64{
		positions[0].Position,
		positions[1].Position,
		positions[2].Position,
	})
}

func TestPowermoveSavedFilterDoesNotRepairView(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	s := db.NewSession()
	defer s.Close()
	u := &user.User{ID: 1}
	view := &ProjectView{
		ProjectID: -2,
		Title:     "Unmaterialized view",
		ViewKind:  ProjectViewKindList,
	}
	_, err := s.Insert(view)
	require.NoError(t, err)
	p := &Powermove{
		Name: "Saved filter",
		Selection: PowermoveSelection{
			ProjectID: -2,
			ViewID:    view.ID,
		},
	}
	require.NoError(t, p.Create(s, u))
	ids := powermoveTestIDs(t, p, s, u)
	require.NotEmpty(t, ids)
	_, err = p.Control(s, u, &PowermoveControl{
		Action:  "set",
		Version: p.Version,
		TaskID:  ids[0],
	})
	require.NoError(t, err)
	_, err = p.Control(s, u, &PowermoveControl{
		Action:  "advance",
		Version: p.Version,
	})
	require.NoError(t, err)
	count, err := s.Where(builder.Eq{"project_view_id": view.ID}).Count(&TaskPosition{})
	require.NoError(t, err)
	assert.Zero(t, count, "GO and membership reads must not materialize task/view positions")
}

func TestPowermoveDefaultDirectSetBeyondEnumerationLimit(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	s := db.NewSession()
	defer s.Close()
	u := &user.User{ID: 1}
	tasks := make([]*Task, powermoveMemberLimit+1)
	for i := range tasks {
		tasks[i] = &Task{ID: int64(10000 + i), Index: int64(10000 + i), ProjectID: 1, CreatedByID: 1, Title: "Large live list"}
	}
	for chunk := range slices.Chunk(tasks, idChunkSize) {
		_, err := s.Insert(chunk)
		require.NoError(t, err)
	}
	p, err := DefaultPowermove(s, u)
	require.NoError(t, err)
	_, err = p.Members(s, u)
	require.Error(t, err, "full enumeration is bounded")
	target := tasks[len(tasks)-2].ID
	state, err := p.Control(s, u, &PowermoveControl{
		Action:  "set",
		Version: p.Version,
		TaskID:  target,
	})
	require.NoError(t, err, "setting one ID must not enumerate the large list")
	require.Equal(t, target, state.Task.ID)
	state, err = p.Control(s, u, &PowermoveControl{
		Action:  "advance",
		Version: p.Version,
	})
	require.NoError(t, err)
	assert.Equal(t, tasks[len(tasks)-1].ID, state.Task.ID)
	count, err := s.Where(builder.Eq{"powermove_id": p.ID}).Count(&PowermoveTask{})
	require.NoError(t, err)
	assert.Zero(t, count, "default membership is derived, never frozen")
}

func TestPowermoveEmptyAndDeletedTask(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	s := db.NewSession()
	defer s.Close()
	u := &user.User{ID: 1}
	p := &Powermove{
		Name:      "Empty",
		Selection: PowermoveSelection{Filter: "id = 0"},
	}
	require.NoError(t, p.Create(s, u))
	state, err := p.Control(s, u, &PowermoveControl{
		Action:  "advance",
		Version: p.Version,
	})
	require.NoError(t, err)
	assert.Nil(t, state.Task)
	assert.False(t, state.RoundCompleted)
	p = &Powermove{
		Name:      "Delete current",
		Selection: PowermoveSelection{Filter: "id in 1,3"},
	}
	require.NoError(t, p.Create(s, u))
	_, err = p.Control(s, u, &PowermoveControl{
		Action:  "set",
		Version: p.Version,
		TaskID:  1,
	})
	require.NoError(t, err)
	_, err = s.ID(1).Delete(&Task{})
	require.NoError(t, err)
	state, err = p.Control(s, u, &PowermoveControl{
		Action:  "advance",
		Version: p.Version,
	})
	require.NoError(t, err)
	assert.True(t, state.NeedsPosition)
	assert.Nil(t, state.Task)
	assert.Equal(t, int64(1), p.CurrentTaskID)
}

func TestPowermoveArchivedFavorites(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	s := db.NewSession()
	defer s.Close()
	u := &user.User{ID: 1}
	require.NoError(t, addToFavorites(s, 35, u, FavoriteKindTask))
	p, err := DefaultPowermove(s, u)
	require.NoError(t, err)
	assert.NotContains(t, powermoveTestIDs(t, p, s, u), int64(35))
	custom := &Powermove{
		Name:      "Favorites",
		Selection: PowermoveSelection{ProjectID: -1},
	}
	require.NoError(t, custom.Create(s, u))
	assert.NotContains(t, powermoveTestIDs(t, custom, s, u), int64(35))
	custom = &Powermove{
		Name: "Archived favorites",
		Selection: PowermoveSelection{
			ProjectID:       -1,
			IncludeArchived: true,
		},
	}
	require.NoError(t, custom.Create(s, u))
	assert.Contains(t, powermoveTestIDs(t, custom, s, u), int64(35))
}

func TestPowermoveUserDeletion(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	s := db.NewSession()
	defer s.Close()
	notifications.Fake()
	t.Cleanup(notifications.Unfake)
	u := &user.User{ID: 6}
	p := &Powermove{
		Name:      "Personal",
		Selection: PowermoveSelection{Filter: "id = 25"},
	}
	require.NoError(t, p.Create(s, u))
	other, err := DefaultPowermove(s, &user.User{ID: 1})
	require.NoError(t, err)
	require.NoError(t, DeleteUser(s, u))
	count, err := s.Where(builder.Eq{"owner_id": u.ID}).Count(&Powermove{})
	require.NoError(t, err)
	assert.Zero(t, count)
	count, err = s.Where(builder.Eq{"powermove_id": p.ID}).Count(&PowermoveTask{})
	require.NoError(t, err)
	assert.Zero(t, count)
	exists, err := s.ID(other.ID).Exist(&Powermove{})
	require.NoError(t, err)
	assert.True(t, exists)
}
