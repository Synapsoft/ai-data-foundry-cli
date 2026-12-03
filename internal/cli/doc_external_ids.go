package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"sort"
	"strings"
)

// keyValues holds repeated --set key=value flags. Giving the same key twice is an input error.
type keyValues map[string]string

func (kv keyValues) String() string { return "" }

func (kv keyValues) Set(v string) error {
	k, val, ok := strings.Cut(v, "=")
	k = strings.TrimSpace(k)
	if !ok || k == "" {
		return fmt.Errorf("must be key=value: %q", v)
	}
	if _, dup := kv[k]; dup {
		return fmt.Errorf("key given twice: %q", k)
	}
	kv[k] = val
	return nil
}

// bindDocExternalIDs replaces a document's external IDs. Keys not given are removed.
func bindDocExternalIDs(fs *flag.FlagSet) func(context.Context, *call) error {
	set := keyValues{}
	fs.Var(set, "set", "key=value (repeatable); only given keys are kept, others are removed")
	clearAll := fs.Bool("clear", false, "remove all external IDs")
	from := fs.String("from", "", "JSON object file of external IDs (- for stdin); values must be strings")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		pdID, err := positiveIDArg("projectDocumentId", c.args[0])
		if err != nil {
			return err
		}
		modes := 0
		for _, on := range []bool{len(set) > 0, *clearAll, *from != ""} {
			if on {
				modes++
			}
		}
		if modes != 1 {
			return usageError("give exactly one of --set, --clear, or --from (--set may repeat)")
		}
		ids := map[string]string(set)
		switch {
		case *clearAll:
			ids = map[string]string{}
		case *from != "":
			if ids, err = c.readExternalIDs(*from); err != nil {
				return err
			}
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.ReplaceDocumentExternalIDs(ctx, project, pdID, ids)
		if err != nil {
			return err
		}
		c.notice("set %[2]d external IDs on document %[1]d", res.ID, len(res.ExternalIDs))
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		keys := make([]string, 0, len(res.ExternalIDs))
		for k := range res.ExternalIDs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		tw := c.table()
		fmt.Fprintln(tw, "KEY\tVALUE")
		for _, k := range keys {
			fmt.Fprintf(tw, "%s\t%s\n", k, res.ExternalIDs[k])
		}
		return tw.Flush()
	}
}

// readExternalIDs reads the --from JSON object. Only string values are accepted, since numbers lose leading zeros.
func (c *call) readExternalIDs(path string) (map[string]string, error) {
	b, err := c.readInput(path, "external IDs")
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || raw == nil {
		return nil, usageError("--from must be a JSON object")
	}
	ids := make(map[string]string, len(raw))
	for k, v := range raw {
		var s string
		if !bytes.HasPrefix(bytes.TrimSpace(v), []byte(`"`)) || json.Unmarshal(v, &s) != nil {
			return nil, usageError("--from values must be strings (key %q); quote values like 009339", k)
		}
		ids[k] = s
	}
	return ids, nil
}
