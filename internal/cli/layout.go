package cli

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// A leading ~ is expanded because a value written with quotes reaches here as
// a literal character.
func (a *app) root() string {
	root := a.env.Getenv("WT_ROOT")
	if root == "" {
		data := a.env.Getenv("XDG_DATA_HOME")
		if data == "" {
			data = a.env.Home + "/.local/share"
		}
		root = data + "/worktrees"
	}
	if strings.HasPrefix(root, "~") {
		root = a.env.Home + root[1:]
	}
	return strings.TrimSuffix(root, "/")
}

func (a *app) resolve(p string) string {
	if !filepath.IsAbs(p) {
		p = filepath.Join(a.env.Dir, p)
	}
	return resolveAbs(filepath.Clean(p))
}

func resolveAbs(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p
	}
	return filepath.Join(resolveAbs(parent), filepath.Base(p))
}

func (a *app) isDir(p string) bool {
	if !filepath.IsAbs(p) {
		p = filepath.Join(a.env.Dir, p)
	}
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func (a *app) worktreePath(main, branch string) string {
	return a.root() + "/" + filepath.Base(filepath.Dir(main)) + "/" + filepath.Base(main) + "/" +
		strings.ReplaceAll(branch, "/", "-")
}

func within(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, dir+"/")
}

func inLayout(p, root string) bool {
	rel, ok := strings.CutPrefix(p, root+"/")
	if !ok {
		return false
	}
	parts := strings.Split(rel, "/")
	return len(parts) == 3 && parts[0] != "" && parts[1] != "" && parts[2] != ""
}

func layoutDirs(root string) []string {
	var out []string
	for _, owner := range subdirs(root, true) {
		for _, repo := range subdirs(owner, true) {
			out = append(out, subdirs(repo, false)...)
		}
	}
	return out
}

func subdirs(dir string, follow bool) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := dir + "/" + e.Name()
		if e.IsDir() {
			out = append(out, p)
		} else if follow && e.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				out = append(out, p)
			}
		}
	}
	return out
}

// A worktree's .git is a file naming its gitdir, relative to the worktree when
// not absolute.
func head(dir string) string {
	name := filepath.Base(dir)
	gitdir := dir + "/.git"
	if fi, err := os.Stat(gitdir); err == nil && fi.Mode().IsRegular() {
		line := firstLine(gitdir)
		if line == "" {
			return name
		}
		gitdir = strings.TrimPrefix(line, "gitdir: ")
		if !filepath.IsAbs(gitdir) {
			gitdir = dir + "/" + gitdir
		}
	}
	line := firstLine(gitdir + "/HEAD")
	if line == "" {
		return name
	}
	if b, ok := strings.CutPrefix(line, "ref: refs/heads/"); ok {
		return b
	}
	return line[:min(7, len(line))]
}

func firstLine(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	s := bufio.NewScanner(f)
	s.Scan()
	return s.Text()
}

func label(dir, root string) string {
	return filepath.Dir(strings.TrimPrefix(dir, root+"/")) + " " + head(dir)
}
