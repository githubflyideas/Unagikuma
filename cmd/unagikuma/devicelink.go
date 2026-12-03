package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/store"
)

const deviceLinkUsage = `Usage: unagikuma device-link [--data DIR] [--url ADDRESS] [--minutes N] [USER]

Makes a short-lived link that marks a new browser as a known device of USER
(default: admin). Run it on the machine where Unagikuma runs; it may keep running.

When someone floods sign-ins for USER with wrong passwords, the account is
locked for every browser that has never signed in. A known device can still
sign in. Open the link in the new browser, then sign in as usual: the link
signs nobody in by itself.

  --data DIR     the data directory (default: %s)
  --url ADDRESS  the console's address, e.g. https://monitor.example.com
  --minutes N    how long the link works (default 15, at most 60)
`

func runDeviceLink(args []string) error {
	fs := flag.NewFlagSet("device-link", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", defaultDataDir(), "")
	base := fs.String("url", "", "")
	minutes := fs.Int("minutes", 15, "")
	if err := fs.Parse(interleavedFlags(args, map[string]bool{"data": true, "url": true, "minutes": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Printf(deviceLinkUsage, defaultDataDir())
			return nil
		}
		fmt.Fprintf(os.Stderr, "unagikuma device-link: %v\n\n"+deviceLinkUsage, err, defaultDataDir())
		os.Exit(2)
	}
	if fs.NArg() > 1 || *minutes < 1 || *minutes > 60 {
		fmt.Fprintf(os.Stderr, deviceLinkUsage, defaultDataDir())
		os.Exit(2)
	}
	user := "admin"
	if fs.NArg() == 1 {
		user = fs.Arg(0)
	}
	if _, err := os.Stat(filepath.Join(*data, "core.db")); err != nil {
		return fmt.Errorf("no Unagikuma data in %s: pass the data directory with --data DIR", *data)
	}
	st, err := store.Open(*data, store.Options{Tool: true})
	if err != nil {
		return err
	}
	defer st.Close()
	if _, err := st.UserID(user); err != nil {
		return fmt.Errorf("no account %q", user)
	}
	tok, err := st.DeviceToken(user, time.Now().Add(time.Duration(*minutes)*time.Minute))
	if err != nil {
		return err
	}
	path := "/device?t=" + url.QueryEscape(tok)
	if *base != "" {
		path = strings.TrimRight(*base, "/") + path
	}
	fmt.Printf("Open this in the new browser within %d minutes, then sign in as %s:\n\n  %s\n\n", *minutes, user, path)
	if *base == "" {
		fmt.Println("Put the console's address in front of it (or pass --url).")
	}
	return nil
}
