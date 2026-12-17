package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/cluster"
)

const peerIdentityFile = "cluster-peer-identities.json"

// Only authenticated agent/master sessions introduce independent peer CAs.
func (a *App) peerIdentities() []cluster.PeerAddr {
	var out []cluster.PeerAddr
	if b, err := os.ReadFile(a.dataPath(peerIdentityFile)); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	if a.master != nil {
		out = append(out, a.master.PeerIdentities()...)
	}
	a.am.mu.Lock()
	ag := a.am.agent
	a.am.mu.Unlock()
	if ag != nil {
		for _, v := range ag.Peers() {
			if v.Fingerprint != "" {
				out = append(out, cluster.PeerAddr{Name: v.Name, Addr: v.Addr, Fingerprint: v.Fingerprint})
			}
		}
	}
	return out
}

func (a *App) peerTrust(addr string) ([]string, string) {
	var pins []string
	name := ""
	if a.pki != nil {
		pins = append(pins, a.pki.Fingerprint(), a.pki.PeerIdentity().Fingerprint())
	}
	a.am.mu.Lock()
	if m := a.am.member; m != nil {
		pins = append(pins, m.Fingerprint)
	}
	a.am.mu.Unlock()
	for _, p := range a.peerIdentities() {
		if strings.TrimPrefix(p.Addr, "https://") == addr && p.Fingerprint != "" {
			pins = append(pins, p.Fingerprint)
			name = p.Name
		}
	}
	return pins, name
}

func (a *App) persistPeerIdentities() {
	// New authenticated announcements replace an address's former identity.
	byAddr := map[string]cluster.PeerAddr{}
	for _, p := range a.peerIdentities() {
		if p.Addr != "" && p.Fingerprint != "" {
			byAddr[p.Addr] = p
		}
	}
	var peers []cluster.PeerAddr
	for _, p := range byAddr {
		peers = append(peers, p)
	}
	if len(peers) == 0 {
		return
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].Addr < peers[j].Addr })
	b, err := json.Marshal(peers)
	if err != nil {
		return
	}
	if old, _ := os.ReadFile(a.dataPath(peerIdentityFile)); bytes.Equal(old, b) {
		return
	}
	_ = writePeerAtomic(a.dataPath(peerIdentityFile), b)
}

func writePeerAtomic(path string, b []byte) error {
	return writeFileAtomic(path, b, 0o600)
}

// writeFileAtomic replaces path with b as one step: the bytes go to a
// temporary file in the same directory, reach the disk, and only then take
// the old file's place, so a crash or a full disk part-way leaves the
// previous copy rather than half of the new one.
func writeFileAtomic(path string, b []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	err = f.Chmod(mode)
	if err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	// The rename itself reaches the disk with the directory.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}
