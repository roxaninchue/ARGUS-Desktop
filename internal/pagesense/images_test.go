package pagesense

import (
	"strings"
	"testing"
)

// Benchmark 2026-12-15 #7: a store page showed the same dog photo for every product and the agent called the listings
// "fully rendered". The read now says so; a page whose pictures differ says nothing.
func TestImagesLine(t *testing.T) {
	for _, c := range []struct {
		name string
		in   Images
		want string
	}{
		{"one photo for six products", Images{N: 6, Same: 6, Src: "sl-404.jpg"}, "Images on screen: 6 of 6 are the same picture (sl-404.jpg)."},
		{"two broken", Images{N: 4, Broken: 2, Same: 1, Bad: []string{"Backpack", "bike-light.jpg"}}, "Images on screen: 2 didn't load: Backpack, bike-light.jpg."},
		{"both", Images{N: 7, Broken: 1, Same: 6, Src: "dog.jpg", Bad: []string{"Onesie"}}, "6 of 7 are the same picture (dog.jpg); 1 didn't load: Onesie"},
		{"all different", Images{N: 6, Same: 1, Src: "a.jpg"}, ""},
		{"a logo twice", Images{N: 8, Same: 2, Src: "logo.png"}, ""},
		{"three of ten", Images{N: 10, Same: 3, Src: "badge.png"}, ""},
		{"no pictures", Images{}, ""},
	} {
		got := c.in.Line()
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if strings.Contains(ImagesJS, "%") {
		t.Fatal("ImagesJS is pasted into a format string: no '%' in it")
	}
}
