// Adapted from EcoPaste 2.0 panel_empty.go. The artwork is rendered by NSGo.
package app

import (
	"github.com/haoch1/EcoPaste/internal/i18n"
	kubai "github.com/nsgo-dev/nsgo-icons-kubai"
	"github.com/nsgo-dev/nsgo/core"
)

type emptyState struct {
	Kind   emptyStateKind
	Title  string
	Detail string
}

// emptyStateKind selects the Kubai illustration for a scenario.
type emptyStateKind int

const (
	emptyKindNone emptyStateKind = iota
	emptyKindHistory
	emptyKindSearch
	emptyKindText
	emptyKindImage
	emptyKindFiles
	emptyKindFavorites
	emptyKindLink
	emptyKindEmail
	emptyKindColor
	emptyKindPath
)

// emptyStateFor resolves the placeholder shown when the panel has no rows.
// A search query wins so the copy is about the search, then the collection
// selected in the capsule bar, then the content category. The collection and
// category combine, so an active category inside a group or favorites gets
// copy that names the narrower scope.
func emptyStateFor(rows int, query, filter string, favorite bool, group string) emptyState {
	switch {
	case rows > 0:
		return emptyState{}
	case query != "":
		return emptyState{
			Kind:   emptyKindSearch,
			Title:  i18n.T(i18n.PanelNoMatches),
			Detail: i18n.T(i18n.PanelNoMatchesDetail),
		}
	case group != "":
		if filter != "" {
			return emptyState{
				Kind:   emptyKindHistory,
				Title:  i18n.Tf(i18n.PanelEmptyGroupFilter, i18n.T(emptyTypeLabel(filter))),
				Detail: i18n.T(i18n.PanelEmptyGroupFilterDetail),
			}
		}
		return emptyState{
			Kind:   emptyKindHistory,
			Title:  i18n.T(i18n.PanelEmptyGroup),
			Detail: i18n.T(i18n.PanelEmptyGroupDetail),
		}
	case favorite:
		if filter != "" {
			return emptyState{
				Kind:   emptyKindFavorites,
				Title:  i18n.Tf(i18n.PanelEmptyFavoriteFilter, i18n.T(emptyTypeLabel(filter))),
				Detail: i18n.T(i18n.PanelEmptyFavoriteFilterDetail),
			}
		}
		return categoryEmptyState("favorite")
	default:
		return categoryEmptyState(filter)
	}
}

// emptyTypeLabel names the missing record type in an empty-state title, so a
// group or favorites view says exactly which kind is absent instead of only
// reporting that the whole collection is empty.
func emptyTypeLabel(filter string) i18n.Key {
	switch filter {
	case "text":
		return i18n.PanelEmptyTypeText
	case "image":
		return i18n.PanelEmptyTypeImage
	case "files":
		return i18n.PanelEmptyTypeFiles
	case "url":
		return i18n.PanelEmptyTypeLink
	case "email":
		return i18n.PanelEmptyTypeEmail
	case "color":
		return i18n.PanelEmptyTypeColor
	case "path":
		return i18n.PanelEmptyTypePath
	default:
		return i18n.PanelEmptyTypeText
	}
}

func categoryEmptyState(filter string) emptyState {
	switch filter {
	case "text":
		return emptyState{
			Kind:   emptyKindText,
			Title:  i18n.T(i18n.PanelEmptyText),
			Detail: i18n.T(i18n.PanelEmptyTextDetail),
		}
	case "image":
		return emptyState{
			Kind:   emptyKindImage,
			Title:  i18n.T(i18n.PanelEmptyImage),
			Detail: i18n.T(i18n.PanelEmptyImageDetail),
		}
	case "files":
		return emptyState{
			Kind:   emptyKindFiles,
			Title:  i18n.T(i18n.PanelEmptyFiles),
			Detail: i18n.T(i18n.PanelEmptyFilesDetail),
		}
	case "favorite":
		return emptyState{
			Kind:   emptyKindFavorites,
			Title:  i18n.T(i18n.PanelEmptyFavorites),
			Detail: i18n.T(i18n.PanelEmptyFavoritesDetail),
		}
	case "url":
		return emptyState{
			Kind:   emptyKindLink,
			Title:  i18n.T(i18n.PanelEmptyLink),
			Detail: i18n.T(i18n.PanelEmptyLinkDetail),
		}
	case "email":
		return emptyState{
			Kind:   emptyKindEmail,
			Title:  i18n.T(i18n.PanelEmptyEmail),
			Detail: i18n.T(i18n.PanelEmptyEmailDetail),
		}
	case "color":
		return emptyState{
			Kind:   emptyKindColor,
			Title:  i18n.T(i18n.PanelEmptyColor),
			Detail: i18n.T(i18n.PanelEmptyColorDetail),
		}
	case "path":
		return emptyState{
			Kind:   emptyKindPath,
			Title:  i18n.T(i18n.PanelEmptyPath),
			Detail: i18n.T(i18n.PanelEmptyPathDetail),
		}
	default:
		return emptyState{
			Kind:   emptyKindHistory,
			Title:  i18n.T(i18n.PanelEmpty),
			Detail: i18n.T(i18n.PanelEmptyDetail),
		}
	}
}

func emptyIconSymbol(kind emptyStateKind) *kubai.Symbol {
	switch kind {
	case emptyKindSearch:
		return kubai.Search()
	case emptyKindText:
		return kubai.FileText()
	case emptyKindImage:
		return kubai.Image()
	case emptyKindFiles:
		return kubai.Folder()
	case emptyKindFavorites:
		return kubai.Star()
	case emptyKindLink:
		return kubai.Link()
	case emptyKindEmail:
		return kubai.Mail()
	case emptyKindColor:
		return kubai.Palette()
	case emptyKindPath:
		return kubai.FolderOpen()
	default:
		return kubai.Clipboard()
	}
}

// emptyKubaiIconSize is the decorative illustration above the empty title.
const emptyKubaiIconSize = 44.0

func (p *panel) empty(c colors) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		state := emptyStateFor(0, p.query.Get(), p.filter.Get(), p.favorite.Get(), p.group.Get())
		if p.loading.Get() {
			return core.View{}
		}
		return core.View{Class: "items-center justify-center", Style: core.Style{Height: core.Pt(370), Gap: 7}, Children: []core.Node{
			kubai.Icon{Symbol: emptyIconSymbol(state.Kind), Size: emptyKubaiIconSize},
			core.Text{Content: state.Title, Style: core.Style{FontSize: 14, Color: c.ink, FontWeight: 500}},
			core.Text{Content: state.Detail, Style: core.Style{FontSize: 12, Color: c.muted}},
		}}
	})
}
