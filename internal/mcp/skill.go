package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Skill is a skill the server offers through the MCP extension io.modelcontextprotocol/skills
// (https://modelcontextprotocol.io/extensions/skills/overview): one file, SKILL.md, the resource
// skill://<Name>/SKILL.md; skills/list and skills/get give its frontmatter and its manifest. It is served whether the
// checkbox is on or not: it holds text of the app, no run data, like the server's instructions.
type Skill struct {
	Name        string // lowercase letters, digits and hyphens: the frontmatter's name and the skill's folder
	Description string // the frontmatter's description
	Text        []byte // SKILL.md (Markdown), which begins with that frontmatter
}

const (
	skillsExtension = "io.modelcontextprotocol/skills"
	skillTTLMs      = 3600000 // the files change only with a new version of the app
)

var skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// skillEntry is a skill as skills/list and skills/get give it.
type skillEntry struct {
	URI         string            `json:"uri"`
	Frontmatter map[string]string `json:"frontmatter"`
	Resources   []skillManifest   `json:"resources"`
}

type skillManifest struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type skillsListParams struct {
	sdk.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

type skillsListResult struct {
	sdk.ResultBase
	ResultType string       `json:"resultType"`
	Skills     []skillEntry `json:"skills"`
	TTLMs      int          `json:"ttlMs"`
	CacheScope string       `json:"cacheScope"`
}

type skillsGetParams struct {
	sdk.ParamsBase
	URI string `json:"uri"`
}

type skillsGetResult struct {
	sdk.ResultBase
	ResultType string     `json:"resultType"`
	Skill      skillEntry `json:"skill"`
	TTLMs      int        `json:"ttlMs"`
	CacheScope string     `json:"cacheScope"`
}

// skillEntries checks the skills and gives their entries.
func skillEntries(skills []Skill) ([]skillEntry, error) {
	var entries []skillEntry
	for _, s := range skills {
		if !skillName.MatchString(s.Name) || s.Description == "" || len(s.Text) == 0 {
			return nil, fmt.Errorf("mcp: the skill %q needs a name, a description and its SKILL.md", s.Name)
		}
		uri, sum := skillURI(s.Name), sha256.Sum256(s.Text)
		entries = append(entries, skillEntry{URI: uri, Frontmatter: map[string]string{"name": s.Name, "description": s.Description},
			Resources: []skillManifest{{URI: uri, Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: len(s.Text)}}})
	}
	return entries, nil
}

func skillURI(name string) string { return "skill://" + name + "/SKILL.md" }

// addSkills serves each skill's SKILL.md as a resource and answers skills/list and skills/get. The capabilities were
// declared when the server was made.
func addSkills(srv *sdk.Server, skills []Skill, entries []skillEntry) error {
	for _, s := range skills {
		uri, text := skillURI(s.Name), string(s.Text)
		srv.AddResource(&sdk.Resource{URI: uri, Name: s.Name + "/SKILL.md", MIMEType: "text/markdown", Size: int64(len(s.Text))},
			func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
				return &sdk.ReadResourceResult{Cacheable: sdk.Cacheable{TTLMs: skillTTLMs},
					Contents: []*sdk.ResourceContents{{URI: uri, MIMEType: "text/markdown", Text: text}}}, nil
			})
	}
	err := sdk.AddReceivingCustomMethod(srv, "skills/list", func(context.Context, *sdk.ServerSession, *skillsListParams) (*skillsListResult, error) {
		return &skillsListResult{ResultType: "complete", Skills: entries, TTLMs: skillTTLMs, CacheScope: "public"}, nil
	})
	if err != nil {
		return err
	}
	return sdk.AddReceivingCustomMethod(srv, "skills/get", func(_ context.Context, _ *sdk.ServerSession, p *skillsGetParams) (*skillsGetResult, error) {
		for _, e := range entries {
			if p != nil && e.URI == p.URI {
				return &skillsGetResult{ResultType: "complete", Skill: e, TTLMs: skillTTLMs, CacheScope: "public"}, nil
			}
		}
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Unknown skill"}
	})
}
