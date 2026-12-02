package scan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// ProjectInfo summarizes manifest, framework, and Git metadata for a directory.
type ProjectInfo struct {
	Name         string
	Root         string
	Framework    string
	Branch       string
	IsWorktree   bool
	WorktreeName string
}

// ListBranch returns the branch name with or without its prefix depending on showPrefix.
func (p ProjectInfo) ListBranch(showPrefix bool) string {
	if p.Branch == "" {
		return ""
	}
	if showPrefix {
		return p.Branch
	}
	if idx := strings.LastIndex(p.Branch, "/"); idx >= 0 && idx+1 < len(p.Branch) {
		return p.Branch[idx+1:]
	}
	return p.Branch
}

// DisplayName returns the preferred row title for a listener.
func (p ProjectInfo) DisplayName(showPrefix bool) string {
	if b := p.ListBranch(showPrefix); b != "" {
		return b
	}
	return p.Name
}

// ResolveProject walks up from directory to infer project name, framework, and Git state.
func ResolveProject(directory, command, home string) ProjectInfo {
	if directory == "" {
		return ProjectInfo{Name: "Unknown"}
	}
	info := ProjectInfo{Name: Clean(filepath.Base(directory))}
	if info.Name == "." || info.Name == "/" || info.Name == "" {
		info.Name = "Unknown"
	}

	var foundManifest bool
	var foundGit bool
	current := filepath.Clean(directory)
	for depth := 0; depth < 32 && current != "" && current != "/" && current != home; depth++ {
		if !foundManifest {
			if name, framework, ok := readManifest(current, command); ok {
				if name != "" {
					info.Name = Clean(name)
				}
				info.Framework = Clean(framework)
				info.Root = current
				foundManifest = true
			}
		}
		if !foundGit {
			if git := resolveGitInDir(current); git.Branch != "" || git.IsWorktree {
				info.Branch = git.Branch
				info.IsWorktree = git.IsWorktree
				if git.IsWorktree {
					info.WorktreeName = Clean(filepath.Base(current))
				}
				if info.Root == "" {
					info.Root = current
				}
				foundGit = true
			}
		}
		if foundManifest && foundGit {
			break
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return info
}

func resolveGitInDir(dir string) GitInfo {
	gitPath := filepath.Join(dir, ".git")
	st, err := os.Lstat(gitPath)
	if err != nil {
		return GitInfo{}
	}
	if st.IsDir() {
		data, err := ReadBounded(filepath.Join(gitPath, "HEAD"), 32768)
		if err != nil {
			return GitInfo{}
		}
		return GitInfo{Branch: BranchName(data)}
	}
	data, err := ReadBounded(gitPath, 32768)
	if err != nil || !strings.HasPrefix(string(data), "gitdir: ") {
		return GitInfo{}
	}
	pointer := strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir: "))
	if !filepath.IsAbs(pointer) {
		pointer = filepath.Join(dir, pointer)
	}
	head, err := ReadBounded(filepath.Join(pointer, "HEAD"), 32768)
	if err != nil {
		return GitInfo{}
	}
	return GitInfo{
		Branch:     BranchName(head),
		IsWorktree: strings.Contains(filepath.ToSlash(pointer), "/worktrees/"),
	}
}

func readManifest(dir, command string) (string, string, bool) {
	if data, err := ReadBounded(filepath.Join(dir, "package.json"), 512*1024); err == nil {
		var pkg struct {
			Name            string            `json:"name"`
			Dependencies    map[string]string `json:"dependencies"`
			DevDependencies map[string]string `json:"devDependencies"`
		}
		if json.Unmarshal(data, &pkg) == nil {
			deps := map[string]string{}
			for k, v := range pkg.Dependencies {
				deps[k] = v
			}
			for k, v := range pkg.DevDependencies {
				deps[k] = v
			}
			return strings.TrimSpace(pkg.Name), jsFramework(deps, command), true
		}
	}
	if data, err := ReadBounded(filepath.Join(dir, "pyproject.toml"), 128*1024); err == nil {
		text := string(data)
		name := tomlName(text, "project")
		if name == "" {
			name = tomlName(text, "tool.poetry")
		}
		return name, pythonFramework(command, text), true
	}
	if data, err := ReadBounded(filepath.Join(dir, "Cargo.toml"), 128*1024); err == nil {
		return tomlName(string(data), "package"), "Rust", true
	}
	if data, err := ReadBounded(filepath.Join(dir, "go.mod"), 64*1024); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "module ") {
				mod := strings.TrimSpace(strings.TrimPrefix(line, "module "))
				return filepath.Base(mod), "Go", true
			}
		}
		return "", "Go", true
	}
	if _, err := os.Lstat(filepath.Join(dir, "Gemfile")); err == nil {
		if _, appErr := os.Lstat(filepath.Join(dir, "config", "application.rb")); appErr == nil {
			return "", "Rails", true
		}
		return "", "Ruby", true
	}
	return "", "", false
}

func jsFramework(deps map[string]string, command string) string {
	lowerCmd := strings.ToLower(command)
	if strings.Contains(lowerCmd, "storybook") {
		if v, ok := deps["storybook"]; ok {
			return labelVersion("Storybook", v)
		}
		for k, v := range deps {
			if strings.HasPrefix(k, "@storybook/") {
				return labelVersion("Storybook", v)
			}
		}
		return "Storybook"
	}
	candidates := [][2]string{
		{"next", "Next.js"},
		{"nuxt", "Nuxt"},
		{"@remix-run/dev", "Remix"},
		{"astro", "Astro"},
		{"@sveltejs/kit", "SvelteKit"},
		{"expo", "Expo"},
		{"@angular/core", "Angular"},
		{"vite", "Vite"},
		{"react-scripts", "Create React App"},
		{"hono", "Hono"},
		{"express", "Express"},
	}
	for _, c := range candidates {
		if v, ok := deps[c[0]]; ok {
			return labelVersion(c[1], v)
		}
	}
	return ""
}

func labelVersion(name, version string) string {
	var digits strings.Builder
	started := false
	for _, r := range version {
		if r >= '0' && r <= '9' {
			started = true
			digits.WriteRune(r)
		} else if started {
			break
		}
	}
	if digits.Len() == 0 {
		return name
	}
	return name + " " + digits.String()
}

func pythonFramework(command, manifest string) string {
	haystack := strings.ToLower(command + " " + manifest)
	for _, pair := range [][2]string{
		{"django", "Django"},
		{"fastapi", "FastAPI"},
		{"flask", "Flask"},
		{"uvicorn", "Uvicorn"},
		{"gunicorn", "Gunicorn"},
	} {
		if strings.Contains(haystack, pair[0]) {
			return pair[1]
		}
	}
	return "Python"
}
