package app

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
)

const usage = "Commands: devices | uploads [count] | revoke <device id> | revoke-all"

// RunCommand manages devices from the command line, also while the server is running.
func RunCommand(getenv func(string) string, args []string, out io.Writer) error {
	store, err := openStore(dataDir(getenv))
	if err != nil {
		return err
	}
	defer store.close()
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	defer table.Flush()

	switch args[0] {
	case "devices":
		devices, err := store.listDevices()
		fmt.Fprintln(table, "ID\tNAME\tSIGNED IN\tLAST SEEN\tUPLOADS")
		for _, d := range devices {
			// %q, because names come from the users and could contain control characters.
			fmt.Fprintf(table, "%s\t%q\t%s\t%s\t%d\n", d.ID, d.Name, d.CreatedAt, d.LastSeenAt, d.Uploads)
		}
		return err
	case "uploads":
		limit := 50
		if len(args) > 1 {
			if limit, err = strconv.Atoi(args[1]); err != nil || limit < 1 {
				return errors.New("Usage: uploads [count]")
			}
		}
		uploads, err := store.listUploads(limit)
		fmt.Fprintln(table, "TIME\tNAME\tFILE\tRESULT\tASSET")
		for _, u := range uploads {
			fmt.Fprintf(table, "%s\t%q\t%q\t%s\t%s\n", u.CreatedAt, u.DeviceName, u.FileName, u.Status, u.AssetID)
		}
		return err
	case "revoke":
		if len(args) < 2 {
			return errors.New("Usage: revoke <device id>")
		}
		count, err := store.revoke(args[1])
		if err == nil && count == 0 {
			err = fmt.Errorf("No device with id %s", args[1])
		}
		if err == nil {
			fmt.Fprintln(out, "Device signed out.")
		}
		return err
	case "revoke-all":
		count, err := store.revokeAll()
		if err == nil {
			fmt.Fprintf(out, "%d device(s) signed out.\n", count)
		}
		return err
	}
	return errors.New(usage)
}
