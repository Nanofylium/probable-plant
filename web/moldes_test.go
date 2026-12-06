package web

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Nanofylium/probable-plant/lang"
)

// Um index.html só com a tag <brachidium tipo=...> vira o site inteiro, sem
// tela e sem reescrever o arquivo; vale também no CGI (hospedagem).
func TestTagComMoldeMontaOSite(t *testing.T) {
	casos := []struct {
		tag     string
		paginas map[string]string // rota -> texto que tem de aparecer
	}{
		{`<brachidium tipo="portal" nome="Folha do Vale" cidade="Aveiro" whatsapp="(93) 99123-4567" email="redacao@folha.com.br">Portal de notícias com agenda.</brachidium>`,
			map[string]string{"/": "Folha do Vale", "/noticias": "Notícias", "/agenda": "Agenda", "/sobre": "Redação", "/contato": "wa.me/5593991234567", "/perguntas": "pauta"}},
		{`<brachidium tipo="blog" nome="Caderno da Vó">Blog de receitas de família.</brachidium>`,
			map[string]string{"/": "Caderno da Vó", "/sobre": "Sobre", "/contato": "Mensagem", "/busca": "Buscar"}},
		{`<brachidium tipo="wiki" nome="Wiki da Horta">Base de conhecimento da horta.</brachidium>`,
			map[string]string{"/": "Wiki da Horta", "/indice": "Glossário", "/wiki/como-contribuir": "Sugerir edição", "/wiki/nao-existe": "ainda não existe", "/recentes": "Mudanças recentes"}},
		{`<brachidium tipo="estatico" nome="Studio Bela" instagram="@bela">Salão de beleza com cortes.</brachidium>`,
			map[string]string{"/": "Studio Bela"}},
		{`<brachidium tipo="associacao" nome="Amigos do Bairro" pix="tesouraria@exemplo.org" mensalidade="25,50">Associação de moradores.</brachidium>`,
			map[string]string{"/": "R$ 25,50", "/associe-se": "Enviar minha ficha", "/assembleias": "Assembleia geral", "/avisos": "Pix", "/transparencia": "Mensalidades recebidas", "/entrar": "Enviar link", "/verificar/NAOEXISTE": "não está ativa"}},
		{`<brachidium tipo="auto" nome="Docs do Projeto">Documentação e manual do projeto.</brachidium>`,
			map[string]string{"/indice": "Índice A–Z"}},
	}
	for _, c := range casos {
		src := "<!doctype html>\n<html><body>\n" + c.tag + "\n</body></html>\n"
		for _, cgi := range []bool{false, true} {
			s, f := assistenteSrv(t, src)
			s.opt.CGI = cgi
			for rota, quer := range c.paginas {
				w := pedir(s, "GET", rota, "", "203.0.113.9")
				if w.Code != 200 || !strings.Contains(w.Body.String(), quer) {
					t.Fatalf("%s %s (cgi=%v): %d, sem %q\n%.600s", c.tag[:30], rota, cgi, w.Code, quer, w.Body.String())
				}
				if strings.Contains(w.Body.String(), "{{") || strings.Contains(w.Body.String(), "⟦") {
					t.Fatalf("%s %s: sobrou marcação de modelo", c.tag[:30], rota)
				}
			}
			if b, _ := os.ReadFile(f); string(b) != src {
				t.Fatal("o arquivo da pessoa não pode mudar")
			}
		}
	}
	s, _ := assistenteSrv(t, `<brachidium tipo="blog">x</brachidium>`)
	for _, a := range []string{"/_brach/molde/blog.css", "/_brach/molde/bootstrap.bundle.min.js", "/_brach/molde/img/mesa.jpg"} {
		if w := pedir(s, "GET", a, "", "127.0.0.1"); w.Code != 200 {
			t.Fatalf("%s: %d", a, w.Code)
		}
	}
	for _, a := range []string{"/_brach/molde/../moldes.go", "/_brach/molde/img/../../modelos/blog.tmpl"} {
		if w := pedir(s, "GET", a, "", "127.0.0.1"); w.Code == 200 {
			t.Fatalf("%s não deveria sair", a)
		}
	}
}

func TestTagSemAtributosAindaAbreOAssistente(t *testing.T) {
	s, _ := assistenteSrv(t, `<brachidium>uma padaria</brachidium>`)
	if w := pedir(s, "GET", "/", "", "127.0.0.1"); !strings.Contains(w.Body.String(), "assistente") {
		t.Fatalf("sem atributos a tag continua chamando o assistente: %.300s", w.Body.String())
	}
}

func TestTagComTipoErradoExplica(t *testing.T) {
	s, _ := assistenteSrv(t, `<brachidium tipo="loja-virtual">x</brachidium>`)
	s.opt.Dev = true
	w := pedir(s, "GET", "/", "", "127.0.0.1")
	if !strings.Contains(w.Body.String(), "blog, portal, wiki, associacao, ponte, estatico") {
		t.Fatalf("o erro deveria listar os tipos: %.400s", w.Body.String())
	}
}

// Caminho inteiro da associação: ficha, aprovação, Pix, "já paguei", baixa.
func TestAssociacaoFichaPixEBaixa(t *testing.T) {
	s, _ := assistenteSrv(t, `<brachidium tipo="associacao" nome="Amigos do Bairro" cidade="Aveiro" pix="tesouraria@exemplo.org" mensalidade="25">Associação.</brachidium>`)
	if w := pedir(s, "GET", "/", "", "203.0.113.7"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	// ficha entra como Pendente, com código do link privado
	t0 := lang.NewTable()
	for k, v := range map[string]string{"nome": "Maria Silva", "email": "m@x.org", "status": "Ativo", "desde": time.Now().AddDate(0, -2, 0).Format("2006-01-02"), "codigo": "ABCDEF1234"} {
		t0.SetStr(k, v)
	}
	id, err := s.Store.Insert("socios", t0)
	if err != nil || id == 0 {
		t.Fatal(err)
	}
	w := pedir(s, "GET", "/socio/ABCDEF1234", "", "203.0.113.7")
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "br.gov.bcb.pix") || !strings.Contains(body, "540525.00") || !strings.Contains(body, "<svg class=\"brach-qr\"") {
		t.Fatalf("área do sócio sem Pix: %d %.500s", w.Code, body)
	}
	if n := s.Store.Count("mensalidades"); n != 3 {
		t.Fatalf("queria 3 mensalidades (2 meses atrás até agora), veio %d", n)
	}
	if w := pedir(s, "GET", "/socio/ERRADO123", "", "203.0.113.7"); w.Code != 404 {
		t.Fatalf("código errado deveria dar 404: %d", w.Code)
	}
	if w := pedir(s, "GET", "/verificar/ABCDEF1234", "", "203.0.113.7"); !strings.Contains(w.Body.String(), "Carteirinha válida") {
		t.Fatal("verificação")
	}
	if w := pedir(s, "GET", "/tesouraria", "", "203.0.113.7"); w.Code != 302 && w.Code != 303 {
		t.Fatalf("tesouraria sem login deveria redirecionar: %d", w.Code)
	}
}
