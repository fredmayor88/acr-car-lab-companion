package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"regexp"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Skill is a skill the server offers through the MCP extension io.modelcontextprotocol/skills
// (https://modelcontextprotocol.io/extensions/skills/overview): its files are resources skill://<Name>/<Path>, and
// skills/list and skills/get give its frontmatter and the manifest of its files. It is served whether the checkbox is
// on or not: it holds text of the app, no run data, like the server's instructions.
type Skill struct {
	Name        string      // lowercase letters, digits and hyphens: the frontmatter's name and the skill's folder
	Description string      // the frontmatter's description
	Files       []SkillFile // the first is SKILL.md, which begins with that frontmatter
}

// SkillFile is a file of a skill.
type SkillFile struct {
	Path string // in the skill's folder, as "references/grip.md"
	Text []byte // Markdown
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
		if !skillName.MatchString(s.Name) || s.Description == "" || len(s.Files) == 0 || s.Files[0].Path != "SKILL.md" {
			return nil, fmt.Errorf("mcp: the skill %q needs a name, a description and SKILL.md first", s.Name)
		}
		e := skillEntry{URI: skillURI(s.Name, "SKILL.md"), Frontmatter: map[string]string{"name": s.Name, "description": s.Description}}
		seen := map[string]bool{}
		for _, f := range s.Files {
			if !fs.ValidPath(f.Path) || seen[f.Path] {
				return nil, fmt.Errorf("mcp: the skill %s has a wrong or repeated file %q", s.Name, f.Path)
			}
			seen[f.Path] = true
			sum := sha256.Sum256(f.Text)
			e.Resources = append(e.Resources, skillManifest{URI: skillURI(s.Name, f.Path), Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: len(f.Text)})
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func skillURI(name, path string) string { return "skill://" + name + "/" + path }

// addSkills serves the skills' files as resources and answers skills/list and skills/get. The capabilities were
// declared when the server was made.
func addSkills(srv *sdk.Server, skills []Skill, entries []skillEntry) error {
	for _, s := range skills {
		for _, f := range s.Files {
			uri, text := skillURI(s.Name, f.Path), string(f.Text)
			srv.AddResource(&sdk.Resource{URI: uri, Name: s.Name + "/" + f.Path, MIMEType: "text/markdown", Size: int64(len(f.Text))},
				func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
					return &sdk.ReadResourceResult{Cacheable: sdk.Cacheable{TTLMs: skillTTLMs},
						Contents: []*sdk.ResourceContents{{URI: uri, MIMEType: "text/markdown", Text: text}}}, nil
				})
		}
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
