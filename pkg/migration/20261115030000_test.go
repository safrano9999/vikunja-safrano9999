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

package migration

import (
	"encoding/json"
	"testing"

	"code.vikunja.io/api/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestPowermoveMigration(t *testing.T) {
	x, err := db.CreateTestEngine()
	require.NoError(t, err)
	require.NoError(t, x.DropTables(powermoveTasks20261115030000{}, powermoves20261115030000{}))
	t.Cleanup(func() { require.NoError(t, x.DropTables(powermoveTasks20261115030000{}, powermoves20261115030000{})) })
	require.NoError(t, migratePowermoves20261115030000(x))
	owner := int64(1)
	for _, id := range []int64{1, 2, 3} {
		row := &powermoves20261115030000{
			ID:        id,
			OwnerID:   owner,
			Name:      "Custom",
			Selection: json.RawMessage(`{}`),
			Version:   1,
		}
		if id == 1 {
			row.DefaultOwnerID = &owner
		}
		_, err := x.Insert(row)
		require.NoError(t, err)
	}
	_, err = x.Insert(&powermoves20261115030000{
		ID:             4,
		OwnerID:        owner,
		DefaultOwnerID: &owner,
		Name:           "Duplicate",
		Selection:      json.RawMessage(`{}`),
	})
	require.Error(t, err, "one default per owner")
	position := int64(1)
	_, err = x.Insert(&powermoveTasks20261115030000{
		PowermoveID: 2,
		TaskID:      1,
		Source:      "filter",
		Position:    &position,
	})
	require.NoError(t, err)
	_, err = x.Insert(&powermoveTasks20261115030000{
		PowermoveID: 2,
		TaskID:      1,
		Source:      "include",
	})
	require.Error(t, err, "membership deduplicates by task ID")
	_, err = x.Insert(&powermoveTasks20261115030000{
		PowermoveID: 2,
		TaskID:      2,
		Source:      "filter",
		Position:    &position,
	})
	require.Error(t, err, "positions are unique")
	for _, id := range []int64{3, 4} {
		_, err = x.Insert(&powermoveTasks20261115030000{
			PowermoveID: 2,
			TaskID:      id,
			Source:      "exclude",
		})
		require.NoError(t, err, "multiple excluded rows can have a null position")
	}
}
