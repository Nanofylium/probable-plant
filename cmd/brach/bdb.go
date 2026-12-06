package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Nanofylium/probable-plant/lang"
	"github.com/Nanofylium/probable-plant/web"
)

const bdbAjuda = `Brachidium DB: o banco de dados próprio do 3-Brachidium.

  brach db consulta PASTA "consulta" [--escrever] [--json]
  brach db console PASTA [--escrever]     digite consultas uma por linha (sair: .sair)
  brach db servir PASTA [--porta 7070] [--aberto]
                                         servidor HTTP com chave (POST /consulta)
  brach db chaves PASTA                    cria chaves novas (leitura e escrita)
  brach db copia PASTA [arquivo]           cópia de segurança do banco

PASTA pode ser a pasta de um site (usa data/brach.db), a pasta do banco ou o
arquivo brach.db. Se não existir, um banco novo é criado nela.

Consultas (português ou SQL):
  socios onde status = "Ativo" e valor > 20 ordenar nome limite 10
  contar socios onde cidade = Camaçari
  agrupar vendas por mes soma total, contar
  SELECT nome, valor FROM socios WHERE valor >= 50 ORDER BY valor DESC
  inserir em socios {"nome": "Ana", "valor": 30}
  atualizar socios definir status = "Inativo" onde id = 7
  apagar de socios onde status = "Teste"
  criar indice socios status      ·  indices  ·  colecoes
`

// abrirBDB acha o banco a partir de uma pasta de site, pasta de dados ou arquivo.
func abrirBDB(alvo string) (*web.Store, error) {
	if st, err := os.Stat(alvo); err == nil && !st.IsDir() {
		return web.OpenStore(filepath.Dir(alvo))
	} else if err == nil {
		for _, sub := range []string{"", "data", "dados"} {
			if _, e := os.Stat(filepath.Join(alvo, sub, "brach.db")); e == nil {
				return web.OpenStore(filepath.Join(alvo, sub))
			}
		}
		// pasta de um site ainda sem dados: o banco vai em data/, como no servidor
		if arquivoDoSite(alvo) != "" {
			return web.OpenStore(filepath.Join(alvo, "data"))
		}
	}
	return web.OpenStore(alvo)
}

func bdbCmd(args []string) int {
	if len(args) < 2 || args[0] == "ajuda" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(bdbAjuda)
		if len(args) == 0 {
			return 0
		}
		return 2
	}
	sub, alvo := args[0], args[1]
	var resto []string
	escrever, comoJSON, aberto, porta := false, false, false, "7070"
	for i := 2; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--escrever" || a == "-w":
			escrever = true
		case a == "--json":
			comoJSON = true
		case a == "--aberto":
			aberto = true
		case a == "--porta" && i+1 < len(args):
			i++
			porta = args[i]
		case strings.HasPrefix(a, "--"):
			fmt.Fprintln(os.Stderr, "opção desconhecida:", a)
			return 2
		default:
			resto = append(resto, a)
		}
	}
	st, err := abrirBDB(alvo)
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		return 1
	}
	switch sub {
	case "consulta", "query", "q":
		if len(resto) == 0 {
			fmt.Fprintln(os.Stderr, `uso: brach db consulta PASTA "socios onde ..."`)
			return 2
		}
		r, err := st.Consultar(strings.Join(resto, " "), web.OpcoesConsulta{Escrever: escrever})
		if err != nil {
			fmt.Fprintln(os.Stderr, "erro:", err)
			return 1
		}
		mostrarBDB(os.Stdout, r, comoJSON)
		return 0
	case "console", "shell":
		return consoleBDB(st, escrever)
	case "servir", "serve":
		return servirBDB(st, porta, aberto)
	case "chaves", "chave":
		l, e, err := novasChaves(st)
		if err != nil {
			fmt.Fprintln(os.Stderr, "erro:", err)
			return 1
		}
		fmt.Println("Chaves novas (as antigas deixam de valer). Guarde agora: elas não aparecem de novo.")
		fmt.Println("  leitura:", l)
		fmt.Println("  escrita:", e)
		return 0
	case "copia", "cópia", "backup":
		dest := filepath.Join(filepath.Dir(st.Arquivo()), "copias", "brach-"+time.Now().Format("20060102-150405")+".db")
		if len(resto) > 0 {
			dest = resto[0]
		}
		n, err := st.Copia(dest)
		if err != nil {
			fmt.Fprintln(os.Stderr, "erro:", err)
			return 1
		}
		fmt.Printf("Cópia feita: %s (%d KB). Para voltar, ponha o arquivo no lugar de %s.\n", dest, (n+1023)/1024, st.Arquivo())
		return 0
	}
	fmt.Fprintln(os.Stderr, "comando desconhecido: brach db", sub)
	fmt.Print(bdbAjuda)
	return 2
}

func mostrarBDB(w io.Writer, r *web.Resultado, comoJSON bool) {
	if comoJSON {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(r)
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(r.Colunas, "\t"))
	for _, l := range r.Linhas {
		cel := make([]string, len(l))
		for i, v := range l {
			cel[i] = celula(v)
		}
		fmt.Fprintln(tw, strings.Join(cel, "\t"))
	}
	tw.Flush()
	info := fmt.Sprintf("%d linha(s) em %.2f ms", len(r.Linhas), r.Ms)
	if r.Afetou > 0 {
		info += fmt.Sprintf(", %d registro(s) escrito(s)", r.Afetou)
	}
	if r.Mais {
		info += fmt.Sprintf("; mostrando só as primeiras %d (use limite)", web.LimitePadrao)
	}
	if r.Plano != "" {
		info += "; " + r.Plano
	}
	fmt.Fprintln(w, "("+info+")")
}

func celula(v any) string {
	switch x := v.(type) {
	case nil:
		return "·"
	case string:
		x = strings.ReplaceAll(x, "\n", " ")
		if r := []rune(x); len(r) > 60 {
			x = string(r[:59]) + "…"
		}
		return x
	case float64:
		return fmt.Sprint(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func consoleBDB(st *web.Store, escrever bool) int {
	fmt.Printf("Brachidium DB em %s. Digite uma consulta (ajuda: .ajuda, sair: .sair).\n", st.Arquivo())
	if !escrever {
		fmt.Println("Só leitura. Para mudar dados, abra com --escrever.")
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for {
		fmt.Print("bdb> ")
		if !sc.Scan() {
			fmt.Println()
			return 0
		}
		q := strings.TrimSpace(sc.Text())
		switch q {
		case "":
			continue
		case ".sair", ".exit", "sair", "exit", "quit":
			return 0
		case ".ajuda", "ajuda", "help":
			fmt.Print(bdbAjuda)
			continue
		}
		r, err := st.Consultar(q, web.OpcoesConsulta{Escrever: escrever})
		if err != nil {
			fmt.Println("erro:", err)
			continue
		}
		mostrarBDB(os.Stdout, r, false)
	}
}

// ---------- servidor ----------

func hashChave(k string) string {
	h := sha256.Sum256([]byte(k))
	return hex.EncodeToString(h[:])
}

func gerarChave(prefixo string) string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return prefixo + hex.EncodeToString(b)
}

// novasChaves troca as chaves; só o resumo (SHA-256) fica guardado no banco.
func novasChaves(st *web.Store) (string, string, error) {
	l, e := gerarChave("bdbl_"), gerarChave("bdbe_")
	if err := st.SetMeta("bdb:chave-leitura", hashChave(l)); err != nil {
		return "", "", err
	}
	return l, e, st.SetMeta("bdb:chave-escrita", hashChave(e))
}

// permissaoBDB diz o que a chave do pedido deixa fazer: "", "ler" ou "escrever".
func permissaoBDB(st *web.Store, r *http.Request) string {
	k := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if k == "" {
		k = r.Header.Get("X-Chave")
	}
	if k == "" {
		return ""
	}
	h := []byte(hashChave(k))
	if e := st.Meta("bdb:chave-escrita"); e != "" && subtle.ConstantTimeCompare(h, []byte(e)) == 1 {
		return "escrever"
	}
	if l := st.Meta("bdb:chave-leitura"); l != "" && subtle.ConstantTimeCompare(h, []byte(l)) == 1 {
		return "ler"
	}
	return ""
}

// handlerBDB atende POST /consulta {"consulta": "..."} com a chave no
// cabeçalho Authorization: Bearer <chave>.
func handlerBDB(st *web.Store) http.Handler {
	mux := http.NewServeMux()
	resp := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(v)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			resp(w, 404, map[string]string{"erro": "não existe; use POST /consulta"})
			return
		}
		resp(w, 200, map[string]any{"banco": "Brachidium DB", "versao": lang.Version, "uso": `POST /consulta {"consulta": "socios onde ..."} com Authorization: Bearer <chave>`})
	})
	mux.HandleFunc("/consulta", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			resp(w, 405, map[string]string{"erro": "use POST"})
			return
		}
		perm := permissaoBDB(st, r)
		if perm == "" {
			time.Sleep(400 * time.Millisecond) // atrasa quem tenta adivinhar
			resp(w, 401, map[string]string{"erro": "chave inválida ou ausente"})
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			resp(w, 400, map[string]string{"erro": "pedido inválido"})
			return
		}
		q := strings.TrimSpace(string(body))
		if strings.HasPrefix(q, "{") {
			var in struct {
				Consulta string `json:"consulta"`
				Q        string `json:"q"`
			}
			if json.Unmarshal(body, &in) != nil {
				resp(w, 400, map[string]string{"erro": "JSON inválido"})
				return
			}
			q = in.Consulta + in.Q
		}
		res, err := st.Consultar(q, web.OpcoesConsulta{Escrever: perm == "escrever"})
		if err != nil {
			resp(w, 400, map[string]string{"erro": err.Error()})
			return
		}
		resp(w, 200, res)
	})
	return mux
}

func servirBDB(st *web.Store, porta string, aberto bool) int {
	if st.Meta("bdb:chave-escrita") == "" {
		l, e, err := novasChaves(st)
		if err != nil {
			fmt.Fprintln(os.Stderr, "erro:", err)
			return 1
		}
		fmt.Println("Primeira vez: chaves criadas. Guarde agora, elas não aparecem de novo")
		fmt.Println("(para trocar: brach db chaves PASTA).")
		fmt.Println("  leitura:", l)
		fmt.Println("  escrita:", e)
	}
	host := "127.0.0.1"
	if aberto {
		host = "0.0.0.0"
	}
	end := host + ":" + porta
	fmt.Printf("Brachidium DB servindo %s em http://%s\n", st.Arquivo(), end)
	if !aberto {
		fmt.Println("Só este computador acessa. Para a rede, use --aberto (e de preferência HTTPS na frente).")
	}
	srv := &http.Server{Addr: end, Handler: handlerBDB(st), ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		return 1
	}
	return 0
}
