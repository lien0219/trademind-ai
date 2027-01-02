package migrations

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

func TestEmbeddedSQLMigrations(t *testing.T) {
	plan, err := readMigrations(files)
	require.NoError(t, err)
	require.NotEmpty(t, plan)
	require.Equal(t, "0001_inventory_sync_provider_mode.sql", plan[0].Filename)
	require.NotEmpty(t, historyDDL)
}

func TestMigrationPlanAndHistory(t *testing.T) {
	first := &fstest.MapFile{Data: []byte("SELECT 1;\n")}
	plan, err := readMigrations(fstest.MapFS{
		"0002_function.sql": {Data: []byte("DO $$ BEGIN PERFORM 1; PERFORM 2; END $$;\n")},
		"0001_init.sql":     first,
	})
	require.NoError(t, err)
	require.Len(t, plan, 2)
	require.Equal(t, "0001_init.sql", plan[0].Filename)
	require.Equal(t, 2, plan[1].Version)
	require.Contains(t, plan[1].body, "1; PERFORM 2;")
	require.NoError(t, verifyHistory(plan, nil))
	require.NoError(t, verifyHistory(plan, []record{plan[0].record}))
	require.NoError(t, verifyHistory(plan, []record{plan[0].record, plan[1].record}))

	windows, err := readMigrations(fstest.MapFS{"0001_init.sql": {Data: []byte("SELECT 1;\r\n")}})
	require.NoError(t, err)
	require.Equal(t, plan[0].Checksum, windows[0].Checksum)

	edited := plan[0].record
	edited.Checksum = plan[1].Checksum
	require.ErrorContains(t, verifyHistory(plan, []record{edited}), "checksum mismatch")
	renamed := plan[0].record
	renamed.Filename = "0001_renamed.sql"
	require.Error(t, verifyHistory(plan, []record{renamed}))
	require.Error(t, verifyHistory(plan, []record{plan[1].record}))
	require.Error(t, verifyHistory(plan[:1], []record{plan[0].record, plan[1].record}))
}

func TestRejectInvalidSQLMigrations(t *testing.T) {
	valid := &fstest.MapFile{Data: []byte("SELECT 1;")}
	for name, source := range map[string]fstest.MapFS{
		"missing":            {},
		"zero":               {"0000_init.sql": valid},
		"gap":                {"0001_init.sql": valid, "0003_late.sql": valid},
		"duplicate":          {"0001_init.sql": valid, "0001_other.sql": valid},
		"malformed":          {"0001_Bad-Name.sql": valid},
		"nontransactional":   {"0001_create_index_notx.sql": valid},
		"blank":              {"0001_init.sql": {Data: []byte(" \n")}},
		"reserved delimiter": {"0001_init.sql": {Data: []byte("$tm_file$")}},
		"invalid encoding":   {"0001_init.sql": {Data: []byte{0xff}}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := readMigrations(source)
			require.Error(t, err)
		})
	}
}
