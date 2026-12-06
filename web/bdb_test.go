package web

import (
	"fmt"
	"strings"
	"testing"
)

func bdbTeste(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := OpcoesConsulta{Escrever: true}
	dados := []string{
		`{"nome":"Ana","cidade":"Camaçari","valor":30,"status":"Ativo","cep":"04210-000"}`,
		`{"nome":"Bruno","cidade":"Salvador","valor":"50","status":"Ativo"}`,
		`{"nome":"Carla","cidade":"Camaçari","valor":12.5,"status":"Inativo"}`,
		`{"nome":"Davi","cidade":"Lauro de Freitas","valor":80,"status":"ativo"}`,
	}
	for _, d := range dados {
		if _, err := s.Consultar("inserir em socios "+d, w); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func col(r *Resultado, nome string) []string {
	k := -1
	for i, c := range r.Colunas {
		if c == nome {
			k = i
		}
	}
	var out []string
	for _, l := range r.Linhas {
		out = append(out, fmt.Sprint(l[k]))
	}
	return out
}

func TestBrachidiumConsultas(t *testing.T) {
	s := bdbTeste(t)
	casos := []struct{ q, campo, quer string }{
		{`socios onde status = "Ativo" ordenar nome`, "nome", "Ana Bruno Davi"},
		{`socios onde valor > 20 e cidade = Camaçari`, "nome", "Ana"},
		{`socios onde valor >= 30 ordenar valor desc limite 2`, "nome", "Davi Bruno"},
		{`SELECT nome, valor FROM socios WHERE valor < 40 ORDER BY valor`, "nome", "Carla Ana"},
		{`socios onde cidade contem "freitas" ou nome comeca com b ordenar nome`, "nome", "Bruno Davi"},
		{`socios onde nome em (Ana, Carla) ordenar nome`, "nome", "Ana Carla"},
		{`socios onde nome like 'c%' `, "nome", "Carla"},
		{`socios onde nao (status = ativo) `, "nome", "Carla"},
		{`socios onde cep é nulo ordenar id`, "nome", "Bruno Carla Davi"},
		{`socios onde valor maior ou igual a 50 ordenar nome`, "nome", "Bruno Davi"},
		{`de socios ordenar nome pular 1 limite 2`, "nome", "Bruno Carla"},
		{`contar socios onde status = ativo`, "total", "3"},
		{`SELECT count(*) FROM socios`, "contar", "4"},
		{`agrupar socios por cidade contar, soma valor`, "soma_valor", "42.5 80 50"},
		{`SELECT cidade, count(*) AS n FROM socios GROUP BY cidade ORDER BY n DESC LIMIT 1`, "cidade", "Camaçari"},
		{`agrupar socios por status media valor`, "media_valor", "53.33 12.5"},
	}
	for _, c := range casos {
		r, err := s.Consultar(c.q, OpcoesConsulta{})
		if err != nil {
			t.Errorf("%s: %v", c.q, err)
			continue
		}
		if got := strings.Join(col(r, c.campo), " "); got != c.quer {
			t.Errorf("%s: %s = %q, queria %q (%v)", c.q, c.campo, got, c.quer, r.Linhas)
		}
	}
	// o CEP com zero à esquerda continua texto
	r, _ := s.Consultar(`socios onde nome = Ana`, OpcoesConsulta{})
	if col(r, "cep")[0] != "04210-000" || r.Colunas[0] != "id" || r.Colunas[1] != "nome" {
		t.Errorf("colunas/cep: %v %v", r.Colunas, r.Linhas)
	}
}

func TestBrachidiumEscritaEIndice(t *testing.T) {
	s := bdbTeste(t)
	if _, err := s.Consultar(`apagar de socios onde nome = Ana`, OpcoesConsulta{}); err == nil {
		t.Fatal("escrita sem permissão passou")
	}
	w := OpcoesConsulta{Escrever: true}
	if _, err := s.Consultar(`apagar de socios`, w); err == nil || !strings.Contains(err.Error(), "onde") {
		t.Fatalf("apagar sem onde: %v", err)
	}
	r, err := s.Consultar(`atualizar socios definir status = "Inativo", nota = 9 onde cidade = Salvador`, w)
	if err != nil || r.Afetou != 1 {
		t.Fatalf("atualizar: %v %+v", err, r)
	}
	r, _ = s.Consultar(`socios onde nome = Bruno`, w)
	if col(r, "status")[0] != "Inativo" || col(r, "nota")[0] != "9" || col(r, "valor")[0] != "50" {
		t.Fatalf("atualizar não juntou campos: %v %v", r.Colunas, r.Linhas)
	}
	if _, err := s.Consultar(`INSERT INTO socios (nome, valor) VALUES ('Eva', 7)`, w); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Consultar(`criar indice socios status`, w); err != nil {
		t.Fatal(err)
	}
	r, _ = s.Consultar(`socios onde status = ativo e valor > 40`, OpcoesConsulta{})
	if !strings.Contains(r.Plano, "índice socios.status") || strings.Join(col(r, "nome"), " ") != "Davi" {
		t.Fatalf("índice: %q %v", r.Plano, r.Linhas)
	}
	// o índice acompanha escritas novas
	s.Consultar(`inserir em socios nome = "Fábio", status = Ativo, valor = 99`, w)
	r, _ = s.Consultar(`socios onde status = ativo e valor > 40`, OpcoesConsulta{})
	if strings.Join(col(r, "nome"), " ") != "Fábio Davi" {
		t.Fatalf("índice desatualizado: %v", r.Linhas)
	}
	r, _ = s.Consultar(`indices`, OpcoesConsulta{})
	if len(r.Linhas) != 1 {
		t.Fatalf("indices: %v", r.Linhas)
	}
	r, err = s.Consultar(`apagar de socios onde status = inativo`, w)
	if err != nil || r.Afetou != 2 {
		t.Fatalf("apagar: %v %+v", err, r)
	}
	r, _ = s.Consultar(`colecoes`, OpcoesConsulta{})
	if fmt.Sprint(r.Linhas) != "[[socios 4]]" {
		t.Fatalf("coleções: %v", r.Linhas)
	}
}

func TestBrachidiumErros(t *testing.T) {
	s := bdbTeste(t)
	for _, q := range []string{`socios onde`, `socios onde nome ~ 3`, `socios onde nome = "aberto`, `socios ordenar`, `socios xyz`, `select nome socios`} {
		if _, err := s.Consultar(q, OpcoesConsulta{}); err == nil {
			t.Errorf("%s: deveria dar erro", q)
		}
	}
}
