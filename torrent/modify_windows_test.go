//go:build windows

package torrent

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestModifyLinkTarget(t *testing.T) {
	const link = `D:\work\alias.torrent`
	assert.Equal(t, `D:\data\b.torrent`, modifyLinkTarget(link, `\data\b.torrent`))
	assert.Equal(t, `\\server\share\data\b.torrent`, modifyLinkTarget(`\\server\share\work\alias.torrent`, `\data\b.torrent`))
	assert.Equal(t, `D:\work\b.torrent`, modifyLinkTarget(link, `b.torrent`))
	assert.Equal(t, `C:\data\b.torrent`, modifyLinkTarget(link, `C:\data\b.torrent`))
	assert.Equal(t, `\\server\share\b.torrent`, modifyLinkTarget(link, `\\server\share\b.torrent`))
}
