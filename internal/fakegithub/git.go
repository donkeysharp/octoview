package fakegithub

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// object is a tree, blob, commit, or annotated tag.
type object struct {
	kind   string
	data   []byte
	tree   []map[string]any
	commit map[string]any
}

type gitRepo struct {
	objects map[string]*object
	refs    map[string][2]string // "heads/main" -> type, sha
}

type file struct{ mode, data string }

func sha(parts ...string) string {
	sum := sha1.Sum([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (g *gitRepo) writeTree(files map[string]file) string {
	children := map[string]map[string]file{}
	var entries []map[string]any
	id := "tree"
	for _, path := range slices.Sorted(maps.Keys(files)) {
		f := files[path]
		if dir, rest, nested := strings.Cut(path, "/"); nested {
			if children[dir] == nil {
				children[dir] = map[string]file{}
			}
			children[dir][rest] = f
			continue
		}
		blob := sha("blob", f.data)
		kind := "blob"
		if f.mode == "160000" {
			kind = "commit"
		} else {
			g.objects[blob] = &object{kind: "blob", data: []byte(f.data)}
		}
		entries = append(entries, map[string]any{"path": path, "mode": f.mode, "type": kind, "sha": blob, "size": len(f.data)})
		id += path + blob
	}
	for _, dir := range slices.Sorted(maps.Keys(children)) {
		child := g.writeTree(children[dir])
		entries = append(entries, map[string]any{"path": dir, "mode": "040000", "type": "tree", "sha": child})
		id += dir + child
	}
	s := sha(id)
	g.objects[s] = &object{kind: "tree", tree: entries}
	return s
}

func (g *gitRepo) commit(message string, files map[string]file) string {
	tree := g.writeTree(files)
	s := sha("commit", message, tree)
	g.objects[s] = &object{kind: "commit", commit: map[string]any{
		"sha": s, "message": message, "tree": map[string]any{"sha": tree},
		"author": map[string]any{"name": "Ada Lovelace", "date": "2026-12-01T10:00:00Z"},
	}}
	return s
}

const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xcf\xc0\xf0\x1f\x00\x05\x00\x01\xff\x89\x99=\x1d\x00\x00\x00\x00IEND\xaeB`\x82"

const readme = `# API

The **api** service. See the [guide](docs/guide.md) and the [docs folder](docs).

![Logo](docs/logo.png)

| Port | Use |
| --- | --- |
| 8080 | HTTP |

<script>window.pwned = true</script>
<img src="x" onerror="window.pwned = true">

[bad link](javascript:window.pwned=true)
`

func buildRepo() *gitRepo {
	g := &gitRepo{objects: map[string]*object{}, refs: map[string][2]string{}}
	text := func(s string) file { return file{"100644", s} }
	files := map[string]file{
		"README.md":        text(readme),
		"main.go":          text("package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hello\")\n}\n"),
		"docs/guide.md":    text("# Guide\n\nBack to the [readme](../README.md).\n"),
		"docs/logo.png":    text(png),
		"src/app.go":       text("package src\n\nconst Name = \"api\"\n"),
		"assets/icon.svg":  text(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><script>window.pwned = true</script><circle cx="10" cy="10" r="9"/></svg>`),
		"assets/page.html": text("<h1>hi</h1><script>window.pwned = true</script>"),
		"assets/data.bin":  text("\x00\x01\x02binary"),
		"assets/large.txt": text(strings.Repeat("0123456789abcde\n", 1<<16) + "x"),
		"link":             {"120000", "main.go"},
		"vendor/lib":       {"160000", "submodule"},
	}
	for i := range 1200 {
		files[fmt.Sprintf("many/file-%04d.txt", i)] = text(fmt.Sprintf("file %d\n", i))
	}
	main := g.commit("Add the docs folder\n\nWith a guide.", files)
	login := maps.Clone(files)
	login["src/login.go"] = text("package src\n\nfunc Login() {}\n")
	delete(login, "main.go")
	feature := g.commit("Add login", login)
	old := g.commit("First release", map[string]file{"README.md": text("# Old\n")})

	tag := sha("tag", "v1.0")
	g.objects[tag] = &object{kind: "tag", commit: map[string]any{
		"sha": tag, "tag": "v1.0", "object": map[string]any{"type": "commit", "sha": old},
	}}
	g.refs["heads/main"] = [2]string{"commit", main}
	g.refs["heads/feature/login"] = [2]string{"commit", feature}
	g.refs["heads/both"] = [2]string{"commit", feature}
	g.refs["tags/both"] = [2]string{"commit", old}
	g.refs["tags/v1.0"] = [2]string{"tag", tag}
	return g
}
