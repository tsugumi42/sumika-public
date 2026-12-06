package main

import (
	"context"

	"sumika-native/internal/api"
)

type groupChoice struct {
	character character
	selected  bool
}

type groupCreate struct {
	open, busy bool
	name, err  string
	choices    []groupChoice
	cancel     context.CancelFunc
	generation uint64
}

func (a *app) canCreateGroup() bool {
	if _, ok := a.reader.(api.LocalGroupWriter); !ok {
		return false
	}
	for _, c := range a.caps {
		if c.Name == "local-group" {
			return c.State == api.Ready
		}
	}
	return false
}

func (a *app) beginGroup() {
	g := &a.gc
	g.generation++
	g.open, g.busy, g.name, g.err = true, false, "", ""
	g.choices = nil
	for _, c := range a.chars {
		if c.Err == "" {
			g.choices = append(g.choices, groupChoice{character: c})
		}
	}
}

func (a *app) createGroup() {
	g := &a.gc
	var members []string
	for _, c := range g.choices {
		if c.selected {
			members = append(members, c.character.ID)
		}
	}
	ctx, cancel := context.WithCancel(a.viewCtx)
	g.cancel, g.busy, g.err = cancel, true, ""
	generation, source := g.generation, a.srcGen
	writer := a.reader.(api.LocalGroupWriter)
	req := api.LocalGroupCreate{Name: g.name, Characters: members}
	go func() {
		value, err := writer.CreateLocalGroup(ctx, req)
		cancel()
		a.post(func() {
			if a.srcGen != source || a.gc.generation != generation {
				return
			}
			a.gc.busy, a.gc.cancel = false, nil
			if err != nil {
				a.gc.err = err.Error()
				return
			}
			a.gc.open = false
			a.keys[value.Key.Conversation] = value.Key
			exists := false
			for _, cv := range a.homes {
				exists = exists || cv.Key == value.Key
			}
			if !exists {
				a.homes = append(a.homes, convFromView(value))
				a.dialogRevision++
			}
			a.open(value.Key.Conversation)
		})
	}()
}
