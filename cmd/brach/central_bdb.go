package main

// Brachidium DB na Central: o banco próprio, sempre ligado, sem baixar nada.
// Cada site tem o seu (data/brach.db) e há um banco geral na pasta
// "Brachidium DB", ao lado dos sites. As Análises e o painel de gráficos
// leem daqui; o PostgreSQL continua só como opção.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Nanofylium/probable-plant/web"
)

type bancoInfo struct {
	ID       string         `json:"id"` // "" = banco geral; senão, a pasta do site
	Nome     string         `json:"nome"`
	Arquivo  string         `json:"arquivo"`
	Colecoes map[string]int `json:"colecoes"`
	KB       int64          `json:"kb"`
}

type bdbCentral struct {
	pasta  string // <base>/Brachidium DB
	mu     sync.Mutex
	stores map[string]*web.Store
}

func novoBDBCentral(base string) *bdbCentral {
	return &bdbCentral{pasta: filepath.Join(base, "Brachidium DB"), stores: map[string]*web.Store{}}
}

// pastaDados devolve a pasta do banco escolhido (só o geral ou de um site listado).
func (c *central) pastaDados(id string) (string, string, error) {
	if id == "" {
		return c.bdb.pasta, "Banco geral", nil
	}
	p, ok := c.pastaConhecida(id)
	if !ok {
		return "", "", errors.New("banco não encontrado")
	}
	return filepath.Join(p, "data"), "Site " + filepath.Base(p), nil
}

func (b *bdbCentral) abrir(dir string) (*web.Store, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if s := b.stores[dir]; s != nil {
		return s, nil
	}
	s, err := web.OpenStore(dir)
	if err != nil {
		return nil, err
	}
	b.stores[dir] = s
	return s, nil
}

func (c *central) storeDe(id string) (*web.Store, error) {
	dir, _, err := c.pastaDados(id)
	if err != nil {
		return nil, err
	}
	return c.bdb.abrir(dir)
}

// bancos lista o banco geral e o de cada site que já tem dados.
func (c *central) bancos() []bancoInfo {
	out := []bancoInfo{}
	add := func(id string, criar bool) {
		dir, nome, err := c.pastaDados(id)
		if err != nil {
			return
		}
		if _, err := os.Stat(filepath.Join(dir, "brach.db")); err != nil && !criar {
			return
		}
		s, err := c.bdb.abrir(dir)
		if err != nil {
			return
		}
		bi := bancoInfo{ID: id, Nome: nome, Arquivo: s.Arquivo(), Colecoes: s.Collections()}
		if st, err := os.Stat(s.Arquivo()); err == nil {
			bi.KB = (st.Size() + 1023) / 1024
		}
		out = append(out, bi)
	}
	add("", true)
	for _, s := range c.listar() {
		if !s.Novo {
			add(s.Pasta, false)
		}
	}
	return out
}

func (c *central) bdbConsulta(id, q string, escrever bool) (*web.Resultado, error) {
	s, err := c.storeDe(id)
	if err != nil {
		return nil, err
	}
	return s.Consultar(q, web.OpcoesConsulta{Escrever: escrever})
}

func (c *central) bdbCopia(id string) (string, error) {
	s, err := c.storeDe(id)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(filepath.Dir(s.Arquivo()), "copias", "brach-"+time.Now().Format("20060102-150405")+".db")
	_, err = s.Copia(dest)
	return dest, err
}

// bdbExemplo cria vendas de exemplo no banco geral, com dois gráficos.
func (c *central) bdbExemplo() error {
	s, err := c.storeDe("")
	if err != nil {
		return err
	}
	w := web.OpcoesConsulta{Escrever: true}
	if _, err := s.Consultar(`apagar de vendas_exemplo onde tudo`, w); err != nil {
		return err
	}
	produtos := []struct {
		nome  string
		preco float64
	}{{"Café", 18}, {"Pão de queijo", 6.5}, {"Bolo", 32}, {"Suco", 9}, {"Tapioca", 12}}
	hoje := time.Now()
	for m := 5; m >= 0; m-- {
		mes := hoje.AddDate(0, -m, 0).Format("2006-01")
		for i, p := range produtos {
			q := 20 + (i*13+m*7)%35 + (5-m)*4
			_, err := s.Consultar(fmt.Sprintf(`inserir em vendas_exemplo {"mes": %q, "produto": %q, "quantidade": %d, "valor": %.2f}`, mes, p.nome, q, float64(q)*p.preco), w)
			if err != nil {
				return err
			}
		}
	}
	for _, p := range []painel{
		{Titulo: "Vendas por mês (R$)", Tipo: "linha", X: "mes", Y: "soma_valor", SQL: "agrupar vendas_exemplo por mes soma valor"},
		{Titulo: "Unidades por produto", Tipo: "barra", X: "produto", Y: "soma_quantidade", SQL: "agrupar vendas_exemplo por produto soma quantidade ordenar soma_quantidade desc"},
	} {
		achou := false
		for _, q := range c.bdb.Paineis() {
			if q.Titulo == p.Titulo && q.Motor == "bdb" {
				achou = true
			}
		}
		if !achou {
			p.Motor = "bdb"
			if _, err := c.bdb.SalvarPainel(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------- painel de gráficos (agora guardado com o Brachidium DB) ----------

func (b *bdbCentral) Paineis() []painel {
	ps := []painel{}
	if bs, err := os.ReadFile(filepath.Join(b.pasta, "paineis.json")); err == nil {
		json.Unmarshal(bs, &ps)
		return ps
	}
	// gráficos feitos antes, no PostgreSQL, continuam valendo
	if bs, err := os.ReadFile(filepath.Join(filepath.Dir(b.pasta), "PostgreSQL", "paineis.json")); err == nil {
		json.Unmarshal(bs, &ps)
		for i := range ps {
			if ps[i].Motor == "" {
				ps[i].Motor = "pg"
			}
		}
	}
	return ps
}

func (b *bdbCentral) gravarPaineis(ps []painel) error {
	if err := os.MkdirAll(b.pasta, 0o755); err != nil {
		return err
	}
	bs, _ := json.MarshalIndent(ps, "", "  ")
	return os.WriteFile(filepath.Join(b.pasta, "paineis.json"), bs, 0o644)
}

func (b *bdbCentral) SalvarPainel(p painel) (painel, error) {
	if strings.TrimSpace(p.SQL) == "" || strings.TrimSpace(p.Titulo) == "" {
		return p, errors.New("dê um título e escreva a consulta")
	}
	switch p.Tipo {
	case "barra", "linha", "pizza", "tabela":
	default:
		p.Tipo = "barra"
	}
	if p.Motor != "pg" {
		p.Motor = "bdb"
	}
	ps := b.Paineis()
	if p.ID == "" {
		r := make([]byte, 4)
		rand.Read(r)
		p.ID = hex.EncodeToString(r)
	}
	achou := false
	for i := range ps {
		if ps[i].ID == p.ID {
			ps[i], achou = p, true
		}
	}
	if !achou {
		ps = append(ps, p)
	}
	return p, b.gravarPaineis(ps)
}

func (b *bdbCentral) ApagarPainel(id string) error {
	ps := b.Paineis()
	out := ps[:0]
	for _, p := range ps {
		if p.ID != id {
			out = append(out, p)
		}
	}
	return b.gravarPaineis(out)
}
