package main

import (
	"errors"
	"fmt"
	"log"

	fzfx "github.com/kaliv0/go-fzfx"
)

type Track struct {
	Name      string
	AlbumName string
	Artist    string
}

var tracks = []Track{
	{"foo", "album1", "artist1"},
	{"bar", "album1", "artist1"},
	{"foo", "album2", "artist1"},
	{"baz", "album2", "artist2"},
	{"baz", "album3", "artist2"},
	{"foobar", "album4", "artist3"},
	{"prefix-foo", "album4", "artist3"},
	{"a very long track title that wraps in the preview pane when line wrap is enabled", "album5", "artist4"},
}

func main() {
	fmt.Println("--- single select (bordered, prompt top, framed preview) ---")
	singleExample()
	fmt.Println("--- multi select ---")
	multiExample()
	fmt.Println("--- exact match strategy ---")
	exactExample()
}

func preview(i, _, _ int) string {
	if i == -1 {
		return "no selection"
	}
	return fmt.Sprintf("Track: %s\nArtist: %s\nAlbum: %s\n\nNotes: %s",
		tracks[i].Name,
		tracks[i].Artist,
		tracks[i].AlbumName,
		tracks[i].Name+" / "+tracks[i].AlbumName+" / "+tracks[i].Artist,
	)
}

func layoutOpts() []fzfx.Option {
	return []fzfx.Option{
		fzfx.WithHeader("go-fzfx track example"),
		fzfx.WithPromptPosition(fzfx.PromptPositionTop),
		fzfx.WithBorderedLayout(),
		fzfx.WithPreviewWindow(preview),
		fzfx.WithPreviewWidthPercent(45),
		fzfx.WithPreviewMaxLines(8),
		fzfx.WithPreviewLineWrap(),
	}
}

func singleExample() {
	idx, err := fzfx.Find(
		tracks,
		func(i int) string { return tracks[i].Name },
		append(layoutOpts(),
			fzfx.WithPreselected(func(i int) bool { return i == 1 }),
		)...,
	)
	if errors.Is(err, fzfx.ErrAbort) {
		fmt.Println("cancelled")
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Selected: %s\n", tracks[idx].Name)
}

func multiExample() {
	idxs, err := fzfx.FindMulti(
		tracks,
		func(i int) string { return tracks[i].Name },
		append(layoutOpts(),
			fzfx.WithPreselected(func(i int) bool {
				return tracks[i].Artist == "artist2"
			}),
		)...,
	)
	if errors.Is(err, fzfx.ErrAbort) {
		fmt.Println("cancelled")
		return
	}
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("Selected:")
	for _, idx := range idxs {
		fmt.Printf("- %d (%s)\n", idx, tracks[idx].Name)
	}
}

func exactExample() {
	idx, err := fzfx.Find(
		tracks,
		func(i int) string { return tracks[i].Name },
		append(layoutOpts(),
			fzfx.WithHeader("exact match (try: foo)"),
			fzfx.WithMatchStrategy(fzfx.MatchExact),
		)...,
	)
	if errors.Is(err, fzfx.ErrAbort) {
		fmt.Println("cancelled")
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Selected: %s\n", tracks[idx].Name)
}
