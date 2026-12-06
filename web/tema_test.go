package web

import (
	"strings"
	"testing"
)

const siteSemCSS = `<!doctype html><html><head><title>Oi</title></head><body>
<!-- comentário com <head> dentro, que não pode confundir -->
<page route="/" title="Início"><h1>Olá</h1></page></body></html>`

func TestTemaEntraSozinhoSemCSS(t *testing.T) {
	c, _ := newTCSite(t, siteSemCSS)
	_, body, _ := c.get("/")
	must(t, body, `/_brach/tema.css?v=`+temaVersao, `name="viewport"`)
	if i, j := strings.Index(body, "tema.css"), strings.Index(body, "<title>"); i > j {
		t.Error("o tema tem de vir no começo do <head>, antes do CSS do site")
	}
	code, css, _ := c.get("/_brach/tema.css")
	if code != 200 || !strings.Contains(css, "--brach-cor") {
		t.Fatalf("tema.css: %d", code)
	}
}

func TestTemaRespeitaCSSProprio(t *testing.T) {
	c, _ := newTCSite(t, strings.Replace(siteSemCSS, "<title>", "<style>h1{color:red}</style><title>", 1))
	_, body, _ := c.get("/")
	if strings.Contains(body, "tema.css") {
		t.Error("site com CSS próprio não deveria ganhar o tema sem pedir")
	}
	c2, _ := newTCSite(t, strings.Replace(siteSemCSS, "<body>", `<body><brach-config tema="brachidium" cor="#9a5317" fonte="serifa"><style>h1{color:red}</style>`, 1))
	_, body, _ = c2.get("/")
	must(t, body, "tema.css", "--brach-cor:#9a5317", "--brach-fonte:Georgia")
	c3, _ := newTCSite(t, strings.Replace(siteSemCSS, "<body>", `<body><brach-config tema="nenhum">`, 1))
	_, body, _ = c3.get("/")
	if strings.Contains(body, "tema.css") {
		t.Error(`tema="nenhum" deveria desligar o tema`)
	}
}

func TestTemaCorInvalidaIgnorada(t *testing.T) {
	c, _ := newTCSite(t, strings.Replace(siteSemCSS, "<body>", `<body><brach-config cor="red;}body{display:none">`, 1))
	_, body, _ := c.get("/")
	if strings.Contains(body, "display:none") {
		t.Error("cor inválida entrou no CSS")
	}
}

// O aviso para quem abre o .brach.html direto (brach-fonte) nunca chega ao visitante,
// e as linhas dos erros continuam certas.
func TestBrachFonteSai(t *testing.T) {
	src := strings.Replace(siteSemCSS, "<html>", "<style brach-fonte>\nbody>:not([brach-fonte]){display:none}\n</style>\n<aside brach-fonte>\n<h1>Código do site</h1>\n</aside>\n<html>", 1)
	c, _ := newTCSite(t, src)
	_, body, _ := c.get("/")
	if strings.Contains(body, "brach-fonte") || strings.Contains(body, "Código do site") {
		t.Errorf("o aviso de código apareceu no site: %s", body)
	}
	if got := tirarFonte("a\n<aside brach-fonte>\nx\n</aside>\nb"); got != "a\n\n\n\nb" {
		t.Errorf("tirarFonte mudou as linhas: %q", got)
	}
}
