package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// bindOntologyCreate registers an ontology definition JSON as a draft. Registering alone does not affect extraction.
func bindOntologyCreate(fs *flag.FlagSet) func(context.Context, *call) error {
	name := fs.String("name", "", "draft name (defaults to the definition's name)")
	source := fs.String("source-document", "", "uuid of the document this draft came from")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		if *source != "" {
			if err := ops.ValidateDocumentUUID(*source); err != nil {
				return usageError("--source-document: %v", err)
			}
		}
		b, err := c.readInput(c.args[0], "ontology definition")
		if err != nil {
			return err
		}
		if t := bytes.TrimSpace(b); len(t) == 0 || t[0] != '{' || !json.Valid(t) {
			return usageError("ontology definition must be a JSON object")
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		saved, err := cl.CreateUserOntology(ctx, project, b, *name, *source)
		if err != nil {
			return err
		}
		if saved.Reused {
			c.notice("a draft with the same content exists; nothing new created")
		}
		c.notice("items must be promoted to affect extraction; review them with aidf ontology get %s and promote with aidf ontology approve", saved.UUID)
		if c.g.json {
			return c.printRaw(saved.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, saved.UUID)
		return err
	}
}

func runOntologyList(ctx context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	cl, project, err := c.projectSession(ctx)
	if err != nil {
		return err
	}
	list, err := cl.ListUserOntologies(ctx, project)
	if err != nil {
		return err
	}
	if c.g.json {
		return c.printRaw(list.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "UUID\tNAME\tITEMS\tCREATED")
	for _, d := range list.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", d.UUID, d.Name, countCell(d.ItemCount), d.CreatedAt)
	}
	return tw.Flush()
}

func runOntologyGet(ctx context.Context, c *call) error {
	if err := c.wantArgs(1); err != nil {
		return err
	}
	uuid, err := handleArg("uuid", c.args[0])
	if err != nil {
		return err
	}
	cl, project, err := c.projectSession(ctx)
	if err != nil {
		return err
	}
	d, err := cl.GetUserOntology(ctx, project, uuid)
	if err != nil {
		return err
	}
	if c.g.json {
		return c.printRaw(d.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "ITEM_ID\tKIND\tITEM_KEY\tSTATUS")
	for _, it := range d.Items {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", it.ID, it.Kind, it.ItemKey, it.Status)
	}
	return tw.Flush()
}

func runOntologyConfirmed(ctx context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	cl, project, err := c.projectSession(ctx)
	if err != nil {
		return err
	}
	conf, err := cl.GetConfirmedOntology(ctx, project)
	if err != nil {
		return err
	}
	c.notice("%d confirmed schema items, %d confirmed alignment rules", conf.SchemaItemCount, conf.AlignmentCount)
	if c.g.json {
		return c.printRaw(conf.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "KIND\tITEM_KEY")
	for _, e := range conf.Entries {
		fmt.Fprintf(tw, "%s\t%s\n", e.Kind, e.ItemKey)
	}
	return tw.Flush()
}

func runOntologyApprove(ctx context.Context, c *call) error { return c.decideOntology(ctx, true) }
func runOntologyReject(ctx context.Context, c *call) error  { return c.decideOntology(ctx, false) }

// decideOntology promotes or rejects draft items. With several, the server applies all or none.
func (c *call) decideOntology(ctx context.Context, approve bool) error {
	if len(c.args) < 2 {
		return usageError("requires uuid and at least one itemId")
	}
	uuid, err := handleArg("uuid", c.args[0])
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(c.args)-1)
	for _, a := range c.args[1:] {
		id, err := positiveIDArg("itemId", a)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	cl, project, err := c.projectSession(ctx)
	if err != nil {
		return err
	}
	res, err := cl.DecideOntologyItems(ctx, project, uuid, ids, approve)
	if err != nil {
		return err
	}
	if approve {
		c.notice("promotion applies to future extractions; rerun to update results already extracted")
	}
	if c.g.json {
		return c.printRaw(res.Raw)
	}
	for _, id := range res.ItemIDs {
		fmt.Fprintf(c.app.Stdout, "%d\t%s\n", id, res.Status)
	}
	return nil
}
