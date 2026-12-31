package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"xdos/internal/auth"
	"xdos/internal/config"
	"xdos/internal/db"
)

const userUsage = `usage:
  xdos user add --user <name> --scope <scope> [--role admin|reader] [--stdin]
  xdos user list
  xdos user rm --user <name>`

func runUser(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return exitError{code: 2, msg: userUsage}
	}
	switch args[0] {
	case "add":
		return userAdd(ctx, args[1:])
	case "list":
		return userList(ctx, args[1:])
	case "rm":
		return userRemove(ctx, args[1:])
	default:
		return exitError{code: 2, msg: userUsage}
	}
}

// userAdd creates an account, or replaces the password and scope of one that
// exists. The password is generated unless one is piped in: a password on the
// command line is visible in the process list and stays in shell history.
func userAdd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("user add", flag.ContinueOnError)
	name := fs.String("user", "", "account name")
	scope := fs.String("scope", "", "what this account may see: a comma-separated list, or * for everything")
	role := fs.String("role", auth.RoleReader, "what this account may do: admin configures the deployment from the console, reader opens the cockpit")
	fromStdin := fs.Bool("stdin", false, "read the password from standard input instead of generating one")
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	if *name == "" || *scope == "" {
		return exitError{code: 2, msg: userUsage}
	}

	password := auth.GeneratePassword()
	generated := true
	if *fromStdin {
		read, err := readPassword()
		if err != nil {
			return err
		}
		password, generated = read, false
	}

	users, closePool, err := openUsers(ctx)
	if err != nil {
		return err
	}
	defer closePool()

	if err := users.Put(ctx, *name, *scope, *role, password); err != nil {
		return err
	}

	fmt.Printf("user %s, scope %s, role %s\n", *name, *scope, *role)
	if generated {
		fmt.Printf("password: %s\n", password)
		fmt.Println("this is the only time it is shown")
	}
	return nil
}

func userList(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return exitError{code: 2, msg: userUsage}
	}
	users, closePool, err := openUsers(ctx)
	if err != nil {
		return err
	}
	defer closePool()

	accounts, err := users.List(ctx)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		fmt.Println("no accounts")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "USER\tSCOPE\tROLE\tCREATED\tUPDATED")
	for _, a := range accounts {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", a.ID, a.BranchScope, a.Role,
			a.CreatedAt.Format(time.DateOnly), a.UpdatedAt.Format(time.DateOnly))
	}
	return w.Flush()
}

func userRemove(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("user rm", flag.ContinueOnError)
	name := fs.String("user", "", "account name")
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	if *name == "" {
		return exitError{code: 2, msg: userUsage}
	}

	users, closePool, err := openUsers(ctx)
	if err != nil {
		return err
	}
	defer closePool()

	removed, err := users.Remove(ctx, *name)
	if err != nil {
		return err
	}
	if !removed {
		return exitError{code: 1, msg: fmt.Sprintf("no account named %s", *name)}
	}
	// Sessions are signed rather than stored, but every request reads the
	// account back, so one already issued is refused on its next request.
	fmt.Printf("removed %s; any session it holds is refused from its next request\n", *name)
	return nil
}

func openUsers(ctx context.Context) (*auth.Users, func(), error) {
	cfg, err := config.LoadDatabase()
	if err != nil {
		return nil, nil, err
	}

	pool, err := db.Open(ctx, cfg.URL)
	if err != nil {
		return nil, nil, err
	}
	if err := db.ApplySchema(ctx, pool); err != nil {
		pool.Close()
		return nil, nil, err
	}
	return &auth.Users{Pool: pool}, pool.Close, nil
}

func readPassword() (string, error) {
	scanner := bufio.NewScanner(os.Stdin)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return "", err
		}
		return "", fmt.Errorf("no password on standard input")
	}
	return strings.TrimRight(scanner.Text(), "\r\n"), nil
}
