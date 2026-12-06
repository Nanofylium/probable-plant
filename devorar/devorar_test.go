package devorar

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tarball(t *testing.T, arquivos map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "proj-abc123/", Typeflag: tar.TypeDir, Mode: 0o755})
	for n, c := range arquivos {
		tw.WriteHeader(&tar.Header{Name: "proj-abc123/" + n, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(c))})
		tw.Write([]byte(c))
	}
	tw.WriteHeader(&tar.Header{Name: "proj-abc123/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func servidor(t *testing.T, licenca string, arquivos map[string]string) {
	t.Helper()
	tgz := tarball(t, arquivos)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/fulano/proj":
			lic := `null`
			if licenca != "" {
				lic = `{"spdx_id":"` + licenca + `"}`
			}
			w.Write([]byte(`{"html_url":"https://github.com/fulano/proj","description":"Uma biblioteca de gráficos","default_branch":"main","stargazers_count":42,"private":false,"license":` + lic + `}`))
		case r.URL.Path == "/fulano/proj/tar.gz/main":
			w.Write(tgz)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	APIURL, CodeloadURL = srv.URL, srv.URL
}

var projeto = map[string]string{
	"README.md":          "# Proj\n\nDesenha gráficos de barras no navegador.\n",
	"LICENSE":            "MIT License\n\nCopyright (c) 2024 Fulano de Tal\n\nPermission is hereby granted...\n",
	"package.json":       `{"name":"proj","main":"src/index.js","dependencies":{"d3":"^7"}}`,
	"src/index.js":       "export function barras(){}\nexport function pizza(){}\n",
	"src/estilo.css":     "svg{display:block}\n",
	"test/index.test.js": "test('x',()=>{})\n",
	"node_modules/x.js":  "lixo",
	"img/logo.png":       "\x89PNG\x00\x00binario",
	"../fora.txt":        "não pode sair da pasta",
}

func TestLerAlvo(t *testing.T) {
	for in, quer := range map[string]string{
		"fulano/proj": "fulano/proj", "https://github.com/fulano/proj": "fulano/proj", "github.com/fulano/proj.git": "fulano/proj",
		"https://github.com/fulano/proj/tree/v2": "fulano/proj@v2",
	} {
		r, err := LerAlvo(in)
		got := r.String()
		if r.Ref != "" {
			got += "@" + r.Ref
		}
		if err != nil || got != quer {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
	for _, ruim := range []string{"", "proj", "https://gitlab.com/a/b/c/d", "../etc"} {
		if _, err := LerAlvo(ruim); err == nil {
			t.Errorf("%q deveria falhar", ruim)
		}
	}
}

func TestLicencas(t *testing.T) {
	for spdx, quer := range map[string]string{"MIT": Livre, "Apache-2.0": Livre, "BSD-3-Clause": Livre, "MPL-2.0": Fraca, "GPL-3.0": Estudo, "AGPL-3.0": Estudo, "": Estudo, "NOASSERTION": Estudo, "BUSL-1.1": Estudo} {
		if s, _ := ClassificarLicenca(spdx); s != quer {
			t.Errorf("%s: %s", spdx, s)
		}
	}
}

func TestDevorarLicencaLivre(t *testing.T) {
	servidor(t, "MIT", projeto)
	dir := t.TempDir()
	var perguntou string
	d, err := Devorar(context.Background(), "https://github.com/fulano/proj", Opcoes{Pasta: dir, IA: func(_ context.Context, sis, p string) (string, error) {
		perguntou = p
		return "## O que o projeto faz\n\nGráficos.", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Situacao != Livre || !d.Copiado || !d.MapaPorIA || !d.TemTestes {
		t.Fatalf("%+v", d)
	}
	if len(d.Copyright) != 1 || !strings.Contains(d.Copyright[0], "Fulano de Tal") {
		t.Fatalf("copyright: %v", d.Copyright)
	}
	if strings.Join(d.Dependencias, ",") != "npm: d3" || d.Linguagens[0].Nome != "JavaScript" {
		t.Fatalf("inventário: %v %v", d.Dependencias, d.Linguagens)
	}
	if !strings.Contains(perguntou, "Desenha gráficos") || !strings.Contains(perguntou, "MIT") {
		t.Fatal("a IA não recebeu o README e a licença")
	}
	p := filepath.Join(dir, "fulano-proj")
	for _, f := range []string{"fonte/src/index.js", "fonte/README.md", "LICENCA-ORIGINAL.txt", "CREDITO.md", "MAPA.md", "digestao.json"} {
		if _, err := os.Stat(filepath.Join(p, f)); err != nil {
			t.Errorf("faltou %s", f)
		}
	}
	for _, f := range []string{"fonte/node_modules/x.js", "fonte/img/logo.png", "fonte/link", "fora.txt", "fonte/fora.txt"} {
		if _, err := os.Stat(filepath.Join(p, f)); err == nil {
			t.Errorf("%s não deveria existir", f)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "fora.txt")); err == nil {
		t.Error("escreveu fora da pasta")
	}
	cred, _ := os.ReadFile(filepath.Join(p, "CREDITO.md"))
	if !strings.Contains(string(cred), "Copyright (c) 2024 Fulano de Tal") {
		t.Fatal("crédito sem o copyright")
	}
}

func TestDevorarGPLSoEstudo(t *testing.T) {
	servidor(t, "GPL-3.0", projeto)
	dir := t.TempDir()
	d, err := Devorar(context.Background(), "fulano/proj", Opcoes{Pasta: dir, IA: func(context.Context, string, string) (string, error) {
		return "", errors.New("sem IA")
	}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Situacao != Estudo || d.Copiado || d.MapaPorIA {
		t.Fatalf("%+v", d)
	}
	if _, err := os.Stat(filepath.Join(dir, "fulano-proj", "fonte")); err == nil {
		t.Fatal("GPL não pode ser copiado")
	}
	mapa, _ := os.ReadFile(filepath.Join(dir, "fulano-proj", "MAPA.md"))
	if !strings.Contains(string(mapa), "Não copie arquivos") || !strings.Contains(string(mapa), "componente dos sites") {
		t.Fatalf("mapa por regras: %s", mapa)
	}
}

func TestDevorarNaoAcha(t *testing.T) {
	servidor(t, "MIT", projeto)
	if _, err := Devorar(context.Background(), "fulano/outro", Opcoes{Pasta: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "não encontrado") {
		t.Fatal(err)
	}
}
