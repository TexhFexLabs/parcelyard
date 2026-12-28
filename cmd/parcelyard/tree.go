package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/TexhFexLabs/parcelyard/internal/cli"
	"github.com/TexhFexLabs/parcelyard/internal/server"
)

const exportHelp = `parcelyard export <target> [--verify]

Writes everything in Parcelyard as a real folder tree to <target>, without the trash and earlier states. The areas of
further accounts are included, each in a folder "Account <name>". Every file is checked with SHA-256 while it is copied.
Whatever is at the target and does not come from an earlier export stays untouched.
Run again, the command copies only what is missing or new. It never deletes anything at the target.
The server may keep running.

  --verify    Read back and compare every file at the target, also those of earlier runs
`

const bringInHelp = `parcelyard import <source> [--folder <path>] [--disk <name>] [--account <name>]

Copies everything below <source> into Parcelyard, with folders, dates and checksums. The source is only read.
Symbolic links are not followed. Run again, it skips what is already there.
The server may keep running.

  --folder <path>    Target in Parcelyard, for example Nextcloud. Otherwise the top level
  --disk <name>      Which disk. Otherwise the folder or the default decides
  --account <name>   Into the area of this account instead of that of the admin. It counts there, but is not limited
`

func export(ctx context.Context, args []string) error {
	words, opts, err := cli.Parse(args, "", "verify help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Print(exportHelp)
		return nil
	}
	if len(words) != 1 {
		return errors.New("Something is missing.\n\n" + exportHelp)
	}
	cfg, st, err := existing()
	if err != nil {
		return err
	}
	defer st.Close()
	line := cli.NewLine(os.Stderr)
	report, err := server.Export(ctx, cfg, st, words[0], opts["verify"] != "", line.Step)
	line.End()
	return tell(ctx, report, err, "copied", "were already at the target")
}

func bringIn(ctx context.Context, args []string) error {
	words, opts, err := cli.Parse(args, "folder disk account", "help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Print(bringInHelp)
		return nil
	}
	if len(words) != 1 {
		return errors.New("Something is missing.\n\n" + bringInHelp)
	}
	cfg, st, err := existing()
	if err != nil {
		return err
	}
	defer st.Close()
	line := cli.NewLine(os.Stderr)
	report, err := server.Import(ctx, cfg, st, words[0], opts["account"], cli.SplitPath(opts["folder"]), opts["disk"], line.Step)
	line.End()
	return tell(ctx, report, err, "taken over", "were already in Parcelyard")
}

func tell(ctx context.Context, r *server.TreeReport, err error, done, there string) error {
	if r != nil {
		for _, n := range r.Notes {
			fmt.Println(cli.Plain(n))
		}
		for _, p := range r.Problems {
			fmt.Println("MISSING  " + cli.Plain(p))
		}
		fmt.Printf("%d files %s (%s), %d %s, %d errors\n", r.Files, done, cli.BytesText(r.Bytes), r.There, there, len(r.Problems))
	}
	if ctx.Err() != nil {
		return errors.New("stopped. The same command carries on from there")
	}
	if err == nil && len(r.Problems) > 0 {
		return fmt.Errorf("%d entries are missing, see above", len(r.Problems))
	}
	return err
}
