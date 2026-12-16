package handlers

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestTruncateClientErrorField(t *testing.T) {
	assert.Equal(t, "short", truncateClientErrorField("  short \n", 10))
	assert.Equal(t, "abcde…", truncateClientErrorField("abcdefgh", 5))

	// Cutting inside a multi-byte character must not produce invalid UTF-8.
	truncated := truncateClientErrorField(strings.Repeat("é", 10), 5)
	assert.True(t, utf8.ValidString(truncated))
	assert.Equal(t, "éé…", truncated)
}
