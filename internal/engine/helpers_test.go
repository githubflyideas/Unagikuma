// Test helpers.

package engine

import (
	"github.com/githubflyideas/unagikuma/internal/notify"
)

func spec(name, kind string) ChannelSpec {
	return ChannelSpec{Channel: notify.Channel{Name: name, Kind: kind}}
}
