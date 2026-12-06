// Comando brach: executa programas Brachidium, abre o modo interativo e roda testes.
package main

import (
	"bufio"
	"fmt"
	"github.com/Nanofylium/probable-plant/legado"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Nanofylium/probable-plant/lang"
)

const ajuda = `Brachidium %s

Uso:
  brach                      abre o modo interativo (ou, se houver um index.html com
                           <brachidium> na pasta, abre a tela de criar o site no navegador;
                           com <brachidium tipo="blog|portal|wiki|estatico" nome=...> o site
                           sai pronto, sem tela: veja exemplos/folha-do-vale)
  brach repl                 abre o modo interativo
  brach central              abre a Central do Brachidium no navegador (o mesmo que dois
                           cliques no Windows): sites, criar site, Brachidium DB
                           (banco próprio; PostgreSQL opcional), análises com gráficos e IA local
  brach arquivo.brach [args]   executa um programa
  brach arquivo.lua [args]   executa um programa em Lua 5.4 (na mesma máquina virtual)
  brach run arquivo.brach      o mesmo que acima
  brach check arquivo.brach    só verifica a sintaxe (também aceita um site .brach.html)
  brach novo pasta [--modelo empresa|blog]  cria um site pronto (pasta/site.brach.html)
  brach criar "descrição"    monta um site completo a partir do que você escrever, ex.:
                           brach criar "escola de música chamada Sol Maior em Salvador,
                           com blog, eventos e wiki, azul e elegante"
                           (--pasta X escolhe a pasta; --plano só mostra o que entendeu;
                           --visual X: brachidium, editorial, noturno, vitrine, brutal,
                           suave, minimo ou luxo)
  brach devorar dono/repo    a IA estuda um projeto do GitHub: confere a licença, faz o
                           inventário e escreve Devorados/dono-repo/MAPA.md com o que
                           aproveitar; copia o código só se a licença deixar (MIT, BSD,
                           Apache...), com o crédito (--so-ideias; --sem-ia; --pasta X)
  brach db consulta PASTA "socios onde valor > 20"
                           Brachidium DB, o banco próprio: consultas em português ou SQL,
                           índices, console (brach db console), servidor com chave
                           (brach db servir) e cópia de segurança (brach db copia); brach db ajuda
  brach ia baixar            baixa a IA do Brachidium (llama.cpp + Granite 3.3 2B, 1,5 GB, uma vez
                           só); com ela, a tag <brachidium> cria sites sem GPU e sem chave
  brach ia                   mostra se a IA do Brachidium já está baixada e onde
  brach mundo foto.jpg "descrição"  transforma a foto num passeio 3D (sem GPU: profundidade
                           calculada no processador, cena montada no navegador); no site:
                           {{ mundo("nome") }}  (--nome X; --sem-modelo; --servidor host:porta
                           usa o LingBot-World num servidor com GPU; --ajuda-gpu)
  brach dev site.brach.html    roda o site no computador, com erros detalhados
  brach previa site.brach.html cria site-previa.html: o site pronto num arquivo que abre
                           com dois cliques, sem servidor (para mostrar a alguém)
  brach serve site.brach.html  roda o site em produção (VPS): --porta 8000 --dados pasta --base /sub
  brach cgi [site.brach.html]  atende um pedido CGI (hospedagem compartilhada; automático se o
                           executável for chamado pelo Apache)
  brach test [pasta]         roda os testes (arquivos *_test.brach, funções test_*)
  brach disasm arquivo.brach   mostra o bytecode gerado
  brach version              mostra a versão
`

func main() {
	args := os.Args[1:]
	if os.Getenv("GATEWAY_INTERFACE") != "" && (len(args) == 0 || args[0] != "cgi") {
		os.Exit(cgiMode(""))
	}
	if len(args) == 0 {
		// dois cliques no brach ao lado de um index.html com <brachidium>: abre o
		// assistente; senão, a Central do Brachidium (meus sites, criar, passeio 3D…)
		// (na pasta de onde rodou ou ao lado do programa)
		for _, f := range indexAoLado() {
			if b, err := os.ReadFile(f); err == nil && (reTagBrachidium.Match(b) || legado.TemTag(b)) {
				os.Exit(abrirAssistente(f))
			}
		}
		if cliqueDuplo() || os.Getenv("BRACH_CLIQUE") == "1" {
			os.Exit(modoCentral(true))
		}
		os.Exit(repl())
	}
	switch args[0] {
	case "--bandeja": // ao ligar o computador: Central pronta, sem abrir o navegador
		os.Exit(modoCentral(false))
	case "central":
		os.Exit(modoCentral(true))
	case "-h", "--help", "help", "ajuda":
		fmt.Printf(ajuda, lang.Version)
	case "repl", "interativo":
		os.Exit(repl())
	case "-v", "--version", "version", "versao":
		fmt.Println("brachidium", lang.Version)
	case "run":
		if len(args) < 2 {
			fail("informe o arquivo: brach run arquivo.brach")
		}
		os.Exit(run(args[1], args[2:]))
	case "check":
		if len(args) < 2 {
			fail("informe o arquivo: brach check arquivo.brach")
		}
		if isSite(args[1]) {
			os.Exit(checkSite(args[1]))
		}
		os.Exit(check(args[1:]))
	case "serve", "servir":
		os.Exit(serve(args[1:], false))
	case "previa", "prévia", "preview":
		os.Exit(previa(args[1:]))
	case "criar", "create":
		os.Exit(criar(args[1:]))
	case "novo", "new":
		os.Exit(novo(args[1:]))
	case "ia":
		os.Exit(ia(args[1:]))
	case "devorar", "devour":
		os.Exit(devorarCmd(args[1:]))
	case "db", "bdb", "banco":
		os.Exit(bdbCmd(args[1:]))
	case "mundo", "passeio":
		os.Exit(mundoCmd(args[1:]))
	case "dev":
		os.Exit(serve(args[1:], true))
	case "cgi":
		f := ""
		if len(args) > 1 {
			f = args[1]
		}
		os.Exit(cgiMode(f))
	case "test":
		dir := "."
		if len(args) > 1 {
			dir = args[1]
		}
		os.Exit(test(dir))
	case "disasm":
		if len(args) < 2 {
			fail("informe o arquivo: brach disasm arquivo.brach")
		}
		os.Exit(disasm(args[1]))
	default:
		if isSite(args[0]) {
			os.Exit(serve(args, true))
		}
		os.Exit(run(args[0], args[1:]))
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(2)
}

func newVM(script string, args []string) (*lang.VM, *bufio.Writer) {
	vm := lang.NewVM()
	out := bufio.NewWriterSize(os.Stdout, 32<<10)
	vm.Out = out
	vm.Args = append([]string{script}, args...)
	return vm, out
}

func run(path string, args []string) int {
	vm, out := newVM(path, args)
	var err error
	if strings.HasSuffix(path, ".lua") {
		err = vm.RunLuaFile(path, args)
	} else {
		err = vm.RunFile(path)
	}
	out.Flush()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func check(files []string) int {
	code := 0
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
			continue
		}
		_, err = compileAny(string(src), f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
			continue
		}
		fmt.Println("ok:", f)
	}
	return code
}

// compileAny compila um arquivo .brach ou .lua (pelo nome) sem executar.
func compileAny(src, path string) (*lang.Proto, error) {
	if strings.HasSuffix(path, ".lua") {
		prog, err := lang.ParseLua(src, path)
		if err != nil {
			return nil, err
		}
		return lang.CompileLua(prog, lang.NewModule("lua", path), lang.NewTable(), path)
	}
	prog, err := lang.Parse(src, path)
	if err != nil {
		return nil, err
	}
	return lang.Compile(prog, lang.NewModule("check", path), path)
}

func disasm(path string) int {
	src, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	p, err := compileAny(string(src), path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(lang.Disassemble(p))
	return 0
}

// test procura arquivos *_test.brach e chama cada função test_* deles.
func test(dir string) int {
	var files []string
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, "_test.brach") {
			files = append(files, p)
		}
		return nil
	})
	sort.Strings(files)
	if len(files) == 0 {
		fmt.Println("nenhum arquivo *_test.brach encontrado em", dir)
		return 1
	}
	passed, failed := 0, 0
	start := time.Now()
	for _, f := range files {
		vm, out := newVM(f, nil)
		src, err := os.ReadFile(f)
		if err != nil {
			fmt.Println("ERRO", f, err)
			failed++
			continue
		}
		abs, _ := filepath.Abs(f)
		mod := lang.NewModule(strings.TrimSuffix(filepath.Base(f), ".brach"), abs)
		_, err = vm.RunSource(string(src), abs, mod)
		out.Flush()
		if err != nil {
			fmt.Printf("ERRO  %s\n      %s\n", f, indent(err.Error()))
			failed++
			continue
		}
		var names []string
		for name := range mod.Globals {
			if strings.HasPrefix(name, "test_") {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			_, err := vm.Call(mod.Globals[name], nil)
			out.Flush()
			if err != nil {
				fmt.Printf("FALHOU %s › %s\n      %s\n", filepath.Base(f), name, indent(err.Error()))
				failed++
			} else {
				fmt.Printf("ok     %s › %s\n", filepath.Base(f), name)
				passed++
			}
		}
	}
	fmt.Printf("\n%d passaram, %d falharam (%s)\n", passed, failed, time.Since(start).Round(time.Millisecond))
	if failed > 0 {
		return 1
	}
	return 0
}

func indent(s string) string { return strings.ReplaceAll(s, "\n", "\n      ") }

// repl é o modo interativo: digite código, veja o resultado.
func repl() int {
	fmt.Printf("Brachidium %s — modo interativo. Digite 'sair' para encerrar.\n", lang.Version)
	vm := lang.NewVM()
	vm.Args = []string{"<repl>"}
	mod := lang.NewModule("repl", "<repl>")
	in := bufio.NewReader(os.Stdin)
	vm.In = in
	var buf strings.Builder
	for {
		if buf.Len() == 0 {
			fmt.Print(">> ")
		} else {
			fmt.Print(".. ")
		}
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			if err == io.EOF {
				fmt.Println()
				return 0
			}
			return 1
		}
		if buf.Len() == 0 && (strings.TrimSpace(line) == "sair" || strings.TrimSpace(line) == "exit") {
			return 0
		}
		// quem digita "brach serve index.html" (ou .\brach.exe ...) aqui queria o terminal: roda o comando
		if m := reComandoBrach.FindStringSubmatch(strings.TrimSpace(line)); buf.Len() == 0 && m != nil {
			fmt.Println("(isso é um comando do brach, não código: rodando " + m[1] + ")")
			c := exec.Command(os.Args[0], strings.Fields(m[1])...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			c.Run()
			continue
		}
		buf.WriteString(line)
		src := buf.String()
		if strings.TrimSpace(src) == "" {
			buf.Reset()
			continue
		}
		prog, perr := lang.Parse(src, "<repl>")
		if perr != nil {
			if se, ok := perr.(*lang.SyntaxError); ok && se.Incomplete {
				continue // espera mais linhas
			}
			fmt.Println(perr)
			buf.Reset()
			continue
		}
		buf.Reset()
		// mostra o valor de uma expressão solta
		if len(prog) == 1 {
			if es, ok := prog[0].(*lang.ExprStmt); ok {
				if _, isCall := es.X.(*lang.CallExpr); !isCall || true {
					prog[0] = &lang.ReturnStmt{X: es.X, Line: es.Line}
				}
			}
		}
		p, cerr := lang.Compile(prog, mod, "<repl>")
		if cerr != nil {
			fmt.Println(cerr)
			continue
		}
		res, rerr := vm.Call(&lang.Closure{Proto: p}, nil)
		if rerr != nil {
			fmt.Println(rerr)
			continue
		}
		if res != nil {
			fmt.Println(lang.Repr(res))
		}
	}
}

// indexAoLado: index.html da pasta atual e da pasta do programa.
func indexAoLado() []string {
	out := []string{"index.html"}
	if exe, err := os.Executable(); err == nil {
		if f := filepath.Join(filepath.Dir(exe), "index.html"); f != "index.html" {
			out = append(out, f)
		}
	}
	return out
}
