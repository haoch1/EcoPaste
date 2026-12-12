// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package clipboard

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"path/filepath"
	"strings"

	"github.com/haoch1/EcoPaste/internal/capture"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/settings"
	"github.com/zeebo/blake3"
)

const (
	SummaryMaxChars  = 256
	fileSummaryLines = 4 // Enough for the most spacious list layout.
)

func (s *Store) Capture(ctx context.Context, p Payload, source Source) (bool, error) {
	return s.CaptureWith(ctx, p, source, settings.Default().Clipboard)
}

// CaptureWith stores the first usable representation in the configured
// order. A policy exclusion returns false without touching the store.
func (s *Store) CaptureWith(ctx context.Context, p Payload, source Source, cfg settings.Clipboard) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	var appID string
	if source.Name != "" {
		source.Name = filepath.Base(source.Name)
		appID = strings.ToLower(source.Name)
		if s.SourceApps.BlocksCapture(appID) {
			return false, nil
		}
	}
	item, err := buildItem(ctx, p, cfg)
	if err != nil || item == nil {
		return false, err
	}
	if appID != "" {
		item.SourceAppID = &appID
		item.SourceAppName = &source.Name
		if source.Icon != "" {
			item.SourceAppIcon = &source.Icon
		}
	}
	// A concurrent cleanup must not unlink a PNG about to be referenced.
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	var created bool
	if item.Kind == database.KindImage {
		created, err = s.saveImage(item.Content, p.PNG, false)
		if err != nil {
			return false, err
		}
	}
	_, _, err = s.DB.Upsert(ctx, item)
	if err != nil && created {
		// Keep the file if we cannot establish that it is unreferenced.
		_ = s.RemoveUnreferenced(context.WithoutCancel(ctx), item.Content)
	}
	return err == nil, err
}

// A zero preference removes the user limit. Keep the native allocation
// guard even if an imported setting is zero or larger than MaxBytes.
func captureLimit(mb uint32) int {
	if mb == 0 || mb >= MaxBytes>>20 {
		return MaxBytes
	}
	return int(mb) << 20
}

func buildItem(ctx context.Context, p Payload, cfg settings.Clipboard) (*database.Item, error) {
	if len(p.Text)+len(p.HTML)+len(p.RTF) > MaxBytes || len(p.PNG) > MaxBytes {
		return nil, ErrTooLarge
	}
	maxText := captureLimit(cfg.Capture.MaxTextMB)
	maxImage := captureLimit(cfg.Capture.MaxImageMB)
	// Check all accompanying text before any image is written. A credential
	// can occur in rich markup even if the displayed text looks harmless.
	sensitive := ContainsSecret(p.Text) || ContainsSecret(string(p.HTML)) || ContainsSecret(string(p.RTF))
	if sensitive && !cfg.Sensitive.CollectsSecrets() {
		return nil, nil
	}
	plain := strings.TrimSpace(p.Text)
	for _, kind := range capture.NormalizeOrder(cfg.Capture.Order) {
		switch kind {
		case capture.Files:
			if len(p.Files) > 0 {
				return filesItem(ctx, p.Files)
			}
		case capture.Image:
			if len(p.PNG) > 0 && len(p.PNG) <= maxImage {
				return imageItem(p.PNG)
			}
		case capture.HTML, capture.RTF, capture.Text:
			if plain == "" || len(p.Text) > maxText {
				continue
			}
			if len(p.HTML) > maxText {
				p.HTML = nil
			}
			if len(p.RTF) > maxText {
				p.RTF = nil
			}
			if (kind == capture.HTML && len(p.HTML) == 0) || (kind == capture.RTF && len(p.RTF) == 0) {
				continue
			}
			return textItem(p, kind, sensitive)
		}
	}
	return nil, nil
}

func textItem(p Payload, kind capture.Kind, sensitive bool) (*database.Item, error) {
	size := int64(len(p.Text))
	item := &database.Item{Kind: database.KindText, Content: p.Text, SearchText: &p.Text,
		Summary: summarize(p.Text), Size: &size, IsSensitive: sensitive}
	if kind == capture.Text {
		if k, ok := DetectTextSubKind(p.Text); ok {
			item.SubKind = &k
		}
		return item, nil
	}
	sub := database.SubHTML
	if kind == capture.RTF {
		sub = database.SubRTF
	}
	rich, err := json.Marshal(p.Rich)
	if err != nil {
		return nil, err
	}
	size = int64(len(p.HTML) + len(p.RTF))
	item.Content = string(rich)
	item.SubKind = &sub
	item.ContentHash = database.HashParts(item.Kind, string(sub), "\x00", item.Content, "\x00", p.Text)
	return item, nil
}

// Preserve line breaks for separate title and body rendering. Limit by
// code points without retaining the original (potentially very large) text.
func summarize(text string) *string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	count := 0
	for i := range text {
		if count == SummaryMaxChars {
			text = strings.Clone(text[:i])
			break
		}
		count++
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return &text
}

func filesItem(ctx context.Context, paths []string) (*database.Item, error) {
	kinds, err := inspectFiles(ctx, paths)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(paths)
	if err != nil {
		return nil, err
	}
	if len(encoded) > MaxBytes {
		return nil, ErrTooLarge
	}
	names := make([]string, 0, fileSummaryLines+1)
	for _, path := range paths[:min(len(paths), fileSummaryLines)] {
		names = append(names, filepath.Base(path))
	}
	if extra := len(paths) - len(names); extra > 0 {
		names = append(names, fmt.Sprintf("另有 %d 项", extra))
	}
	summary := strings.Join(names, "\n")
	search := strings.Join(paths, "\n")
	return &database.Item{Kind: database.KindFiles, Content: string(encoded), FileTypes: &kinds, Summary: &summary, SearchText: &search}, nil
}

// DecodeFiles accepts Windows' JSON encoding and newline-separated paths.
func DecodeFiles(content string) []string {
	if strings.HasPrefix(content, "[") {
		var paths []string
		if json.Unmarshal([]byte(content), &paths) != nil {
			return nil
		}
		return paths
	}
	return strings.FieldsFunc(content, func(r rune) bool { return r == '\n' || r == '\r' })
}

func imageItem(data []byte) (*database.Item, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !ValidSize(cfg.Width, cfg.Height) {
		return nil, ErrImage
	}
	name := fmt.Sprintf("%x.png", blake3.Sum256(data))
	w, h, size := int64(cfg.Width), int64(cfg.Height), int64(len(data))
	label := fmt.Sprintf("图片 %d × %d", w, h)
	return &database.Item{Kind: database.KindImage, Content: name, Summary: &label, SearchText: &label, Width: &w, Height: &h, Size: &size}, nil
}
