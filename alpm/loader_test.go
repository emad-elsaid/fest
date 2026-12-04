package alpm

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseUsageValidationAndBackup(t *testing.T) {
	t.Parallel()

	assert.Equal(t, Usage(15), parseUsage(nil))
	assert.Equal(t, UsageSearch, parseUsage([]string{"Search"}))
	assert.Equal(t, UsageSync|UsageInstall, parseUsage([]string{"Sync", "Install"}))

	assert.Equal(t, ValidationSHA256Sum|ValidationSignature,
		parseValidation([]string{"sha256", "pgp"}))
	assert.Equal(t, ValidationNone, parseValidation([]string{"none"}))

	backups := parseBackup([]string{"etc/foo\tHASH", "etc/bar\tOTHER"})
	require.Len(t, backups, 2)
	assert.Equal(t, "etc/foo", backups[0].Name)
	assert.Equal(t, "HASH", backups[0].Hash)
}
