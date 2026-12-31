package chat

import (
	_ "embed"
	"fmt"
	"strings"
	"time"
)

// rules is what the assistant is told about the figures and how to ask for
// them. It is written once, here, for every deployment; what a deployment
// serves is read from the semantic layer at run time and appended.
//
//go:embed prompt.md
var rules string

// systemInstruction is the whole instruction for one turn: the rules, the
// model the semantic layer serves, and the two facts that change from day to
// day — today's date, and how current the data is.
func systemInstruction(meta *Meta, today time.Time, dataUpdatedAt *time.Time) string {
	var b strings.Builder
	b.WriteString(rules)
	b.WriteString("\n# Today\n\n")
	fmt.Fprintf(&b, "Today is %s. ", today.Format("2006-01-02 (Monday)"))
	if dataUpdatedAt != nil {
		fmt.Fprintf(&b, "The data was last collected at %s; nothing after that is in it.", dataUpdatedAt.UTC().Format(time.RFC3339))
	} else {
		b.WriteString("No data has been collected yet.")
	}
	b.WriteString("\n\n# The model this deployment serves\n\n")
	b.WriteString("Every cube, with its measures and dimensions. `time` dimensions go in `timeDimensions`. A cube is scoped to the person's branches by `branch_id` where it has one.\n")
	for _, c := range meta.Cubes {
		fmt.Fprintf(&b, "\n## %s\n", c.Name)
		if c.Description != "" {
			b.WriteString(strings.TrimSpace(c.Description))
			b.WriteString("\n")
		}
		if len(c.Joins) > 0 {
			names := make([]string, 0, len(c.Joins))
			for _, j := range c.Joins {
				names = append(names, j.Name)
			}
			fmt.Fprintf(&b, "Joins: %s\n", strings.Join(names, ", "))
		}
		writeMembers(&b, "Measures", c.Measures)
		writeMembers(&b, "Dimensions", c.Dimensions)
	}
	return b.String()
}

func writeMembers(b *strings.Builder, heading string, members []MetaMember) {
	var shown []MetaMember
	for _, m := range members {
		if m.Public != nil && !*m.Public {
			continue
		}
		shown = append(shown, m)
	}
	if len(shown) == 0 {
		return
	}
	fmt.Fprintf(b, "%s:\n", heading)
	for _, m := range shown {
		fmt.Fprintf(b, "- `%s` (%s)", m.Name, m.Type)
		if d := oneLine(m.Description); d != "" {
			b.WriteString(": ")
			b.WriteString(d)
		}
		b.WriteString("\n")
	}
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
