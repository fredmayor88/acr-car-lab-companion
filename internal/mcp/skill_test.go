package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var testSkill = Skill{
	Name:        "run-help",
	Description: "How to read the runs.",
	Files: []SkillFile{
		{Path: "SKILL.md", Text: []byte("---\nname: run-help\ndescription: How to read the runs.\n---\n\nRead references/a.md.\n")},
		{Path: "references/a.md", Text: []byte("# A\n\nThe topic a.\n")},
	},
}

// the skills extension's messages, as a client reads them
type listSkills struct {
	sdk.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

type skillOut struct {
	URI         string            `json:"uri"`
	Frontmatter map[string]string `json:"frontmatter"`
	Resources   []struct {
		URI    string `json:"uri"`
		Digest string `json:"digest"`
		Size   int    `json:"size"`
	} `json:"resources"`
}

type listSkillsOut struct {
	sdk.ResultBase
	ResultType string     `json:"resultType"`
	Skills     []skillOut `json:"skills"`
	TTLMs      *int       `json:"ttlMs"`
	CacheScope string     `json:"cacheScope"`
}

type getSkill struct {
	sdk.ParamsBase
	URI string `json:"uri"`
}

type getSkillOut struct {
	sdk.ResultBase
	ResultType string   `json:"resultType"`
	Skill      skillOut `json:"skill"`
	TTLMs      *int     `json:"ttlMs"`
	CacheScope string   `json:"cacheScope"`
}

// startWithSkills starts a server with testSkill and a client that can ask for skills.
func startWithSkills(t *testing.T, version string, enabled func() bool, skills []Skill) *served {
	t.Helper()
	old := newClient
	newClient = func() *sdk.Client {
		c := old()
		if err := sdk.AddSendingCustomMethod[*listSkills, *listSkillsOut](c, "skills/list"); err != nil {
			t.Fatal(err)
		}
		if err := sdk.AddSendingCustomMethod[*getSkill, *getSkillOut](c, "skills/get"); err != nil {
			t.Fatal(err)
		}
		return c
	}
	defer func() { newClient = old }()
	return start(t, Options{Enabled: enabled, Analysis: &stand{tools: testTools, answer: echo}, Skills: skills}, version)
}

func TestSkills(t *testing.T) {
	for _, version := range []string{"", versionLegacy} {
		for _, enabled := range []func() bool{on, off} { // the guide holds no run data: served also when off
			t.Run("protocol "+version, func(t *testing.T) {
				s := startWithSkills(t, version, enabled, []Skill{testSkill})
				ctx := context.Background()
				caps := s.cs.InitializeResult().Capabilities
				if _, ok := caps.Extensions["io.modelcontextprotocol/skills"]; !ok || caps.Resources == nil || caps.Tools == nil {
					t.Fatalf("capabilities %+v", caps)
				}
				if caps.Resources.ListChanged || caps.Resources.Subscribe {
					t.Fatalf("resources capability %+v", caps.Resources)
				}

				list, err := sdk.CallCustomMethod[*listSkills, *listSkillsOut](ctx, s.cs, "skills/list", &listSkills{})
				if err != nil {
					t.Fatal(err)
				}
				if list.ResultType != "complete" || list.TTLMs == nil || list.CacheScope != "public" || len(list.Skills) != 1 {
					t.Fatalf("skills/list %+v", list)
				}
				entry := list.Skills[0]
				if entry.URI != "skill://run-help/SKILL.md" || entry.Frontmatter["name"] != "run-help" ||
					entry.Frontmatter["description"] != "How to read the runs." || len(entry.Frontmatter) != 2 {
					t.Fatalf("entry %+v", entry)
				}
				if len(entry.Resources) != 2 {
					t.Fatalf("manifest %+v", entry.Resources)
				}
				for i, f := range testSkill.Files {
					m := entry.Resources[i]
					sum := sha256.Sum256(f.Text)
					if m.URI != "skill://run-help/"+f.Path || m.Digest != "sha256:"+hex.EncodeToString(sum[:]) || m.Size != len(f.Text) {
						t.Fatalf("manifest %d: %+v", i, m)
					}
					// the file as served has that digest and size
					res, err := s.cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: m.URI})
					if err != nil {
						t.Fatal(err)
					}
					if len(res.Contents) != 1 || res.Contents[0].Text != string(f.Text) || res.Contents[0].MIMEType != "text/markdown" ||
						res.Contents[0].URI != m.URI {
						t.Fatalf("resources/read %s: %+v", m.URI, res.Contents)
					}
				}

				got, err := sdk.CallCustomMethod[*getSkill, *getSkillOut](ctx, s.cs, "skills/get", &getSkill{URI: entry.URI})
				if err != nil {
					t.Fatal(err)
				}
				if got.ResultType != "complete" || got.TTLMs == nil || got.CacheScope != "public" || got.Skill.URI != entry.URI ||
					len(got.Skill.Resources) != 2 || got.Skill.Resources[1].Digest != entry.Resources[1].Digest {
					t.Fatalf("skills/get %+v", got)
				}
				for _, uri := range []string{"skill://other/SKILL.md", "skill://run-help/references/a.md", ""} {
					_, err := sdk.CallCustomMethod[*getSkill, *getSkillOut](ctx, s.cs, "skills/get", &getSkill{URI: uri})
					var je *jsonrpc.Error
					if !errors.As(err, &je) || je.Code != jsonrpc.CodeInvalidParams {
						t.Fatalf("skills/get %q: %v", uri, err)
					}
				}
				if _, err := s.cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "skill://run-help/references/b.md"}); err == nil {
					t.Fatal("an unknown file was read")
				}
				// the tools are still there
				if tools, err := s.cs.ListTools(ctx, nil); err != nil || len(tools.Tools) != 2 {
					t.Fatalf("tools: %v", err)
				}
			})
		}
	}
}

func TestNoSkillsNoExtension(t *testing.T) {
	s := start(t, Options{Enabled: on, Analysis: &stand{tools: testTools, answer: echo}}, "")
	caps := s.cs.InitializeResult().Capabilities
	if caps.Resources != nil || len(caps.Extensions) != 0 {
		t.Fatalf("capabilities %+v", caps)
	}
}

func TestABadSkillIsAnError(t *testing.T) {
	for _, sk := range []Skill{
		{Name: "", Description: "x", Files: testSkill.Files},
		{Name: "Run Help", Description: "x", Files: testSkill.Files},
		{Name: "run-help", Description: "", Files: testSkill.Files},
		{Name: "run-help", Description: "x"},
		{Name: "run-help", Description: "x", Files: testSkill.Files[1:]},
		{Name: "run-help", Description: "x", Files: []SkillFile{testSkill.Files[0], {Path: "../a.md"}}},
		{Name: "run-help", Description: "x", Files: []SkillFile{testSkill.Files[0], testSkill.Files[0]}},
	} {
		err := Serve(context.Background(), strings.NewReader(""), nopWriter{}, Options{Enabled: on, Analysis: &stand{tools: testTools}, Skills: []Skill{sk}})
		if err == nil {
			t.Errorf("no error for %+v", sk)
		}
	}
}

type nopWriter struct{}

func (nopWriter) Write(p []byte) (int, error) { return len(p), nil }
