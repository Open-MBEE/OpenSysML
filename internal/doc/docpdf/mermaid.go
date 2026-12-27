package docpdf

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// mermaidRasterizer draws Mermaid blocks with mermaid-cli (mmdc), which every
// document holding one needs: a missing mmdc fails the render.
type mermaidRasterizer struct {
	mmdc string
}

func (*mermaidRasterizer) name() string { return mermaidTool.name }

func (m *mermaidRasterizer) prepare(string) error {
	mmdc, err := mermaidTool.locate("")
	if err != nil {
		return err
	}
	m.mmdc = mmdc
	return nil
}

// mermaidConfig is the Mermaid configuration one chart is drawn with.
type mermaidConfig struct {
	Look        string     `json:"look"`
	Layout      string     `json:"layout"`
	HTMLLabels  bool       `json:"htmlLabels"`
	MaxTextSize int        `json:"maxTextSize"`
	MaxEdges    int        `json:"maxEdges"`
	Flowchart   htmlLabels `json:"flowchart"`
	Class       htmlLabels `json:"class"`
}

type htmlLabels struct {
	HTMLLabels bool `json:"htmlLabels"`
}

// configFor sizes a chart's configuration to its source: plain <text> labels,
// which PDF-oriented SVG renderers draw where <foreignObject> HTML is lost, the
// text and edge limits the whole figure fits under, and the classic look over
// the dagre layout, whose outlines are plain strokes: Mermaid 12's default look
// strokes them with a gradient the paged-media engines do not draw.
func configFor(source string) mermaidConfig {
	config := mermaidConfig{Look: "classic", Layout: "dagre"}
	config.MaxTextSize, config.MaxEdges = view.MermaidLimits(source)
	return config
}

func (m *mermaidRasterizer) draw(ctx context.Context, dir string, source *string, output string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	*source = view.InlineMermaidImages(*source, cwd)
	base := strings.TrimSuffix(output, ".svg")
	input, config := base+".mmd", base+".json"
	if err := os.WriteFile(filepath.Join(dir, input), []byte(*source+"\n"), 0o600); err != nil {
		return err
	}
	settings, err := json.Marshal(configFor(*source))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, config), settings, 0o600); err != nil {
		return err
	}
	args := []string{"--input", input, "--output", output, "--quiet", "--configFile", config}
	if puppeteer := strings.TrimSpace(os.Getenv(MermaidPuppeteerEnv)); puppeteer != "" {
		config, err := puppeteerConfig(puppeteer)
		if err != nil {
			return err
		}
		args = append(args, "--puppeteerConfigFile="+config)
	}
	return runTool(ctx, dir, m.mmdc, args...)
}

// puppeteerConfig is the file MermaidPuppeteerEnv names, absolute and joined to its
// flag, so a value opening with a dash is a path and never a flag of mmdc's.
func puppeteerConfig(path string) (string, error) {
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return "", &Error{Kind: ErrorToolMissing, Tool: path, EnvVar: MermaidPuppeteerEnv}
	}
	return absolute(path)
}
