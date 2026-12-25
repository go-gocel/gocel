package skill

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/workspace"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/internal/extension/host"
)

// skillFileName is the manifest file every skill directory must carry.
// skillFileName 是每个技能目录必须携带的清单文件名。
const skillFileName = "SKILL.md"

// skillSpec is the code blob for this host: the roots to scan. All paths come
// from configuration; nothing is hardcoded (single source of truth).
//
// skillSpec 是本宿主的代码块：待扫描的根目录。所有路径均来自配置，代码不写死
// （单一来源）。
type skillSpec struct {
	Dirs []string `json:"dirs"`
}

// skillInfo is one parsed skill manifest.
// skillInfo 是一份解析后的技能清单。
type skillInfo struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	dir         string
}

// Compiler implements host.CompileFunc: it scans every configured root and
// returns one CallableSpec per skill. A root with no readable skills fails closed
// (an empty artifact is a programming error, not a valid extension).
//
// Compiler 实现 host.CompileFunc：扫描每个配置根目录，并为每个技能返回一个
// CallableSpec。没有任何可读技能的根目录 fail-closed（空产物是编程错误，不是合法
// 扩展）。
func Compiler(_ context.Context, runCtx extension.Run, code []byte) (host.Artifact, error) {
	var spec skillSpec
	if err := json.Unmarshal(code, &spec); err != nil {
		return host.Artifact{}, fmt.Errorf("skill: decode config: %w", err)
	}
	if len(spec.Dirs) == 0 {
		return host.Artifact{}, fmt.Errorf("skill: at least one dir is required")
	}

	roots, err := resolveRoots(runCtx, spec.Dirs)
	if err != nil {
		return host.Artifact{}, err
	}

	infos := scan(roots)
	if len(infos) == 0 {
		return host.Artifact{}, fmt.Errorf("skill: no skills found under %v", spec.Dirs)
	}

	var art host.Artifact
	seen := make(map[string]bool, len(infos))
	for _, info := range infos {
		name := host.SanitizeName(info.Name)
		if name == "" {
			return host.Artifact{}, fmt.Errorf("skill: a skill under %q has an empty name", info.dir)
		}
		if seen[name] {
			return host.Artifact{}, fmt.Errorf("skill: duplicate skill name %q after sanitization", name)
		}
		seen[name] = true
		art.Callables = append(art.Callables, host.CallableSpec{
			Ext: abi.ExtCallable{
				Name:        name,
				Description: info.Description,
				Schema:      emptySchema(),
				Effects:     []admission.Effect{admission.EffectRead},
				// The skill host reads SKILL.md and bundled files and does
				// nothing else; what it provides is exactly what it declares.
				// Without this the kernel's host floor is empty and every
				// skill call is refused before the policy is even asked.
				//
				// 技能宿主只读取 SKILL.md 与附带文件，别无其他；它提供的恰是它声明的。
				// 缺了这一项，内核的宿主底线为空，每次技能调用在问到策略之前即被拒绝。
				Provided: admission.NewEffectSet(admission.EffectRead),
				Source:   extension.HostSkill,
			},
			Inv: &invoker{dir: info.dir},
		})
	}
	return art, nil
}

// invoker is the executable half of one skill: it lazily reads the skill's
// manifest when the model calls the skill, so post-install edits are seen.
//
// invoker 是单个技能的可执行半边：模型调用技能时惰性读取其清单，因此安装后的
// 修改可见。
type invoker struct {
	dir string
}

// Invoke returns the skill's instructions plus a list of supporting files. A
// skill takes no arguments (its value is the instructions themselves).
//
// Invoke 返回技能指引与支撑文件清单。技能不接受参数（其价值即指引本身）。
func (i *invoker) Invoke(ctx context.Context, _ extension.Run, _ string) (out string, err error) {
	start := time.Now()
	skillName := filepath.Base(i.dir)
	obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "skill invoke started",
		slog.Any("skill", skillName))
	defer func() {
		attrs := []slog.Attr{
			slog.Any("skill", skillName),
			slog.Int(obs.KeyResultBytes, len(out)),
			obs.Duration(start),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelWarn, "skill invoke failed", attrs...)
		} else {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "skill invoke finished", attrs...)
		}
	}()
	data, err := os.ReadFile(filepath.Join(i.dir, skillFileName))
	if err != nil {
		return "", fmt.Errorf("skill: read manifest: %w", err)
	}
	out = string(data)
	if extra := supportFiles(i.dir); len(extra) > 0 {
		out += fmt.Sprintf("\n\n[supporting files: %s]", strings.Join(extra, ", "))
	}
	return out, nil
}

// emptySchema is the argument schema of a skill tool: an object with no
// properties.
//
// emptySchema 是技能工具的入参 schema：无属性的对象。
func emptySchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}}
}

// resolveRoots turns the configured roots into absolute directories. An absolute
// root is used as written; a relative one is resolved against the run's
// workspace, because the process working directory is where the binary was
// launched and has nothing to do with the workspace the run was given. With no
// workspace there is nothing to resolve against, so a relative root is an error
// rather than a guess.
//
// resolveRoots 把配置的根目录转为绝对目录。绝对根原样使用；相对根按运行的
// workspace 解析，因为进程工作目录是二进制启动处，与运行被给定的 workspace 无关。
// 无 workspace 时没有任何可解析基准，故相对根作为错误返回而非猜测。
func resolveRoots(runCtx extension.Run, dirs []string) ([]string, error) {
	roots := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if filepath.IsAbs(dir) {
			roots = append(roots, dir)
			continue
		}
		var ws workspace.Workspace
		if runCtx != nil {
			ws = runCtx.Workspace()
		}
		if ws == nil {
			return nil, fmt.Errorf("skill: relative dir %q needs a run workspace to resolve against", dir)
		}
		abs, err := ws.Resolve(dir)
		if err != nil {
			return nil, fmt.Errorf("skill: resolve dir %q: %w", dir, err)
		}
		roots = append(roots, abs)
	}
	return roots, nil
}

// scan enumerates skill manifests under every configured root, sorted by
// name. An unreadable root yields nothing; individual bad skill folders are
// skipped (they must not poison the list).
//
// scan 遍历所有配置根目录下的技能清单，按名称排序。不可读根目录不产出；单个
// 损坏的技能目录被跳过（不污染列表）。
func scan(dirs []string) []skillInfo {
	seen := make(map[string]bool)
	var out []skillInfo
	for _, root := range dirs {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue // missing root: legal, simply nothing there
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(root, e.Name())
			info, ok := parseManifest(dir, e.Name())
			if !ok || seen[info.Name] {
				continue
			}
			seen[info.Name] = true
			out = append(out, info)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// parseManifest reads and parses one SKILL.md; ok is false for any bad folder.
//
// parseManifest 读取并解析一份 SKILL.md；任何损坏目录的 ok 为 false。
func parseManifest(dir, fallbackName string) (skillInfo, bool) {
	data, err := os.ReadFile(filepath.Join(dir, skillFileName))
	if err != nil {
		return skillInfo{}, false
	}
	fm, ok := frontMatter(string(data))
	if !ok {
		return skillInfo{}, false
	}
	var meta skillInfo
	if err := yaml.Unmarshal([]byte(fm), &meta); err != nil {
		return skillInfo{}, false
	}
	if meta.Name == "" {
		meta.Name = fallbackName
	}
	meta.dir = dir
	return meta, true
}

// frontMatter extracts the leading --- delimited YAML block.
// frontMatter 提取开头的 --- 包裹的 YAML 块。
func frontMatter(content string) (string, bool) {
	if !strings.HasPrefix(content, "---") {
		return "", false
	}
	rest := strings.TrimPrefix(content, "---")
	if idx := strings.Index(rest, "\n---"); idx >= 0 {
		return rest[:idx], true
	}
	return "", false
}

// supportFiles lists the non-manifest files a skill carries.
// supportFiles 列出技能携带的非清单文件。
func supportFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Name() != skillFileName {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// compile-time assertion: the skill view satisfies the invoker contract.
// 编译期断言：技能视图满足 invoker 契约。
var _ abi.ExtInvoker = (*invoker)(nil)
