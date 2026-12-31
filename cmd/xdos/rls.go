package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"xdos/internal/rls"
)

const rlsUsage = "usage: xdos rls verify --tenant <name> [--root <path>] [--env] [--db] [--cube]"

func runRLS(args []string) error {
	if len(args) == 0 || args[0] != "verify" {
		return exitError{code: 2, msg: rlsUsage}
	}

	fs := flag.NewFlagSet("rls verify", flag.ContinueOnError)
	tenant := fs.String("tenant", "", "deployment to check")
	root := fs.String("root", ".", "repository root holding tenants/")
	// One flag per check group. Naming none runs every group; naming any runs
	// only the ones named, so a developer changing the cube model can run the
	// group that reads it without a deployment's compose file beside them.
	want := map[string]*bool{
		rls.GroupEnv:  fs.Bool(rls.GroupEnv, false, "check the deployment's settings and compose file"),
		rls.GroupDB:   fs.Bool(rls.GroupDB, false, "check the database's row policies"),
		rls.GroupCube: fs.Bool(rls.GroupCube, false, "check the semantic layer's model against its scope tables"),
	}
	if err := fs.Parse(args[1:]); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	if *tenant == "" {
		return exitError{code: 2, msg: rlsUsage}
	}
	var groups []string
	for _, g := range rls.AllGroups {
		if *want[g] {
			groups = append(groups, g)
		}
	}

	report, err := rls.Verify(*root, *tenant, groups...)
	if err != nil {
		return err
	}

	fmt.Printf("xdos rls verify --tenant %s", *tenant)
	for _, g := range groups {
		fmt.Printf(" --%s", g)
	}
	fmt.Println()
	if len(groups) > 0 {
		fmt.Printf("  checking %s only; the other groups are not verified by this run\n", strings.Join(groups, ", "))
	}
	report.Write(os.Stdout)

	if !report.OK() {
		return exitError{code: 1, msg: "scope checks failed"}
	}
	return nil
}
