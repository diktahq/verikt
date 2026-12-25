package typescript

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/scaffold"
)

func generateProjectMatrix(outputDir, architecture string, capabilities []string, veriktCfg *config.VeriktConfig) (string, error) {
	if err := os.MkdirAll(filepath.Join(outputDir, "docs"), 0o755); err != nil {
		return "", fmt.Errorf("create docs dir: %w", err)
	}

	var sb strings.Builder
	sb.WriteString("# Project Architecture Matrix\n\n")
	fmt.Fprintf(&sb, "**Generated:** %s\n\n", time.Now().Format("2006-01-02"))
	fmt.Fprintf(&sb, "**Language:** TypeScript / Node.js  \n**Architecture:** %s\n\n", architecture)

	if veriktCfg != nil && len(veriktCfg.Capabilities) > 0 {
		fmt.Fprintf(&sb, "**Capabilities:** %s\n\n", strings.Join(veriktCfg.Capabilities, ", "))
	}

	sb.WriteString("## Composition\n\n")
	if err := scaffold.WriteCompositionTable(&sb, templatesFS, architecture, "TypeScript | Strict; the Node version is in `package.json`, the target in `tsconfig.json`", capabilities); err != nil {
		return "", err
	}

	matrixPath := filepath.Join(outputDir, "docs", "PROJECT_ANATOMY.md")
	if err := os.WriteFile(matrixPath, []byte(sb.String()), 0o644); err != nil {
		return "", fmt.Errorf("write project matrix: %w", err)
	}
	return matrixPath, nil
}
