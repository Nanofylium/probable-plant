package legado

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSite(t *testing.T) {
	in := `<` + longo + ` tipo="blog">x</` + longo + `><` + curto + `-config tema="` + longo + `"><` + curto + `>let a = 1</` + curto + `><a href="/_` + curto + `/tema.css">` + curto + `-x</a> uma nepal-qualquer`
	want := `<brachidium tipo="blog">x</brachidium><brach-config tema="brachidium"><brach>let a = 1</brach><a href="/_brach/tema.css">brach-x</a> uma nepal-qualquer`
	if got := Site(in); got != want {
		t.Fatalf("\n%s\n%s", got, want)
	}
	if !TemTag([]byte("<" + Longo + ">")) {
		t.Fatal("TemTag")
	}
}

func TestAtualizarSite(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "site"+ExtSit), []byte("<"+curto+">let a = 1</"+curto+">"), 0o644)
	os.MkdirAll(filepath.Join(d, "data"), 0o755)
	os.WriteFile(filepath.Join(d, "data", Banco), []byte("{}\n"), 0o600)
	AtualizarSite(d)
	b, err := os.ReadFile(filepath.Join(d, "site.brach.html"))
	if err != nil || string(b) != "<brach>let a = 1</brach>" {
		t.Fatalf("%v %q", err, b)
	}
	if _, err := os.Stat(filepath.Join(d, "data", "brach.db")); err != nil {
		t.Fatal("banco não mudou de nome")
	}
	if ArquivoSite(d) != "" {
		t.Fatal("o arquivo antigo ficou")
	}
}
