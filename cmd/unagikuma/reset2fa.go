package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/githubflyideas/unagikuma/internal/store"
)

const reset2FAUsage = `Usage: unagikuma reset-2fa [--data DIR] [USER]

Turns off two-factor sign-in for USER (default admin) and drops the recovery
codes. The password stays; the person sets the second factor up again after
signing in. Run it on the machine that holds the data directory (%s).
`

func runReset2FA(args []string) error {
	fs := flag.NewFlagSet("reset-2fa", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", defaultDataDir(), "")
	if err := fs.Parse(interleavedFlags(args, map[string]bool{"data": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Printf(reset2FAUsage, defaultDataDir())
			return nil
		}
		fmt.Fprintf(os.Stderr, "unagikuma reset-2fa: %v\n\n"+reset2FAUsage, err, defaultDataDir())
		os.Exit(2)
	}
	if fs.NArg() > 1 {
		fmt.Fprintf(os.Stderr, reset2FAUsage, defaultDataDir())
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
	id, err := st.UserID(user)
	if err != nil {
		return fmt.Errorf("there is no user %q", user)
	}
	was := st.TwoFAEnabled(id)
	if err := st.TwoFADisable(id); err != nil {
		return err
	}
	cliAudit(st, "user.2fa_reset", user, map[string]any{"was_on": was})
	if was {
		fmt.Fprintf(os.Stderr, "Two-factor sign-in of %s is off. They sign in with the password and can set it up again.\n", user)
	} else {
		fmt.Fprintf(os.Stderr, "Two-factor sign-in was not on for %s.\n", user)
	}
	return nil
}
