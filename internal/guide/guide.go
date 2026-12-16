// Package guide is the guide for the AI program that asks the MCP server about the player's runs: how to work with the
// tools, what the values mean, and what is not known. One text, given three ways: the server's instructions (the short
// version), the guide tool (by topic), and a skill of the MCP skills extension. The texts are the Markdown files beside
// this file; every claim in them has its source in the site's code, research/game-assumptions.md or the design.
package guide

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/mcp"
)

//go:embed short.md topics/*.md
var files embed.FS

// topics are the guide's topics, in the order the short version lists them: each is topics/<name>.md.
var topics = []string{"workflow", "signs-and-units", "run-file", "physics-model", "setup-values", "grip", "not-known"}

// ToolName is the guide tool's name.
const ToolName = "guide"

const skillName = "acr-run-analysis"

func read(name string) string {
	b, err := files.ReadFile(name)
	if err != nil {
		panic(err) // embedded: the tests read every one
	}
	return string(b)
}

// Short is the short version: the essentials and the list of topics.
func Short() string { return read("short.md") }

// Instructions are the MCP server's instructions: the short version. Its first paragraph, under 512 characters,
// holds the essentials on its own, for an AI program that keeps only the start.
func Instructions() string { return Short() }

// Topics gives the topics' names.
func Topics() []string { return append([]string(nil), topics...) }

// Text gives a topic's text.
func Text(topic string) (string, bool) {
	for _, t := range topics {
		if t == topic {
			return read("topics/" + t + ".md"), true
		}
	}
	return "", false
}

// topicFiles gives the names of the embedded topic files, sorted.
func topicFiles() ([]string, error) {
	entries, err := fs.ReadDir(files, "topics")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		names = append(names, strings.TrimSuffix(e.Name(), ".md"))
	}
	return names, nil
}

// Tool is the guide tool, as the MCP server lists it.
func Tool() mcp.Tool {
	input, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"topic": map[string]any{"type": "string", "enum": topics,
				"description": "The topic to read. Without a topic: the short version and the list of topics."},
		},
		"additionalProperties": false,
	})
	return mcp.Tool{
		Name: ToolName,
		Description: "How to use these tools, what the values mean, and what is not known. Without a topic: the short version and " +
			"the list of topics. Read it before answering a question about a run.",
		Input: input,
	}
}

// Answer is the guide tool's answer: the topic's Markdown text, or the short version without a topic. An unknown
// topic, or another argument, gives the analysis's error answer {"error": "bad-request", "message": ...} with the
// list of topics.
func Answer(args json.RawMessage) json.RawMessage {
	if a := bytes.TrimSpace(args); len(a) == 0 || string(a) == "null" {
		return json.RawMessage(Short())
	}
	var m map[string]json.RawMessage
	var topic string
	if json.Unmarshal(args, &m) != nil || (m["topic"] != nil && json.Unmarshal(m["topic"], &topic) != nil) || len(m) > 1 ||
		(len(m) == 1 && m["topic"] == nil) {
		return refuse("The guide takes one argument, topic.")
	}
	if topic == "" {
		return json.RawMessage(Short())
	}
	text, ok := Text(topic)
	if !ok {
		return refuse(fmt.Sprintf("There is no topic %q.", topic))
	}
	return json.RawMessage(text)
}

func refuse(why string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"error": "bad-request", "message": why + " The topics are " + strings.Join(topics, ", ") + "."})
	return b
}

// With gives the analysis with the guide tool before its own tools. The guide is answered here, in Go, without the
// analysis; the MCP server applies the same rules to it as to every tool (the checkbox included). Its answer is
// Markdown text, not JSON.
func With(a mcp.Analysis) mcp.Analysis { return withGuide{a} }

type withGuide struct{ mcp.Analysis }

func (w withGuide) Tools() ([]mcp.Tool, error) {
	tools, err := w.Analysis.Tools()
	if err != nil {
		return nil, err
	}
	for _, t := range tools {
		if t.Name == ToolName {
			return nil, fmt.Errorf("guide: the analysis has a tool named %s too", ToolName)
		}
	}
	return append([]mcp.Tool{Tool()}, tools...), nil
}

func (w withGuide) Answer(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
	if tool == ToolName {
		return Answer(args), nil
	}
	return w.Analysis.Answer(ctx, tool, args)
}

// skillDescription is the skill's frontmatter description: plain text without a colon, so it is a plain YAML value.
const skillDescription = "How to read the saved runs of the rally game Assetto Corsa Rally with the tools of this server. " +
	"What the values mean, how the suspension and tyre model works, and what is not known."

// Skill is the guide as a skill of the MCP skills extension: SKILL.md is the short version, and each topic is
// references/<topic>.md.
func Skill() mcp.Skill {
	var b strings.Builder
	fmt.Fprintf(&b, "---\nname: %s\ndescription: %s\n---\n\n%s", skillName, skillDescription, Short())
	b.WriteString("\nEach topic is also a file of this skill: ")
	for i, t := range topics {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(path.Join("references", t+".md"))
	}
	b.WriteString(".\n")
	s := mcp.Skill{Name: skillName, Description: skillDescription, Files: []mcp.SkillFile{{Path: "SKILL.md", Text: []byte(b.String())}}}
	for _, t := range topics {
		text, _ := Text(t)
		s.Files = append(s.Files, mcp.SkillFile{Path: "references/" + t + ".md", Text: []byte(text)})
	}
	return s
}
