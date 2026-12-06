package main

import (
	"flag"
	"fmt"
	"github.com/Nanofylium/probable-plant/legado"
	"net"
	"net/http"
	"net/http/cgi"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Nanofylium/probable-plant/ialocal"
	"github.com/Nanofylium/probable-plant/web"
)

// isSite diz se o arquivo é um site (.brach.html / .html) e não um programa .brach.
func isSite(f string) bool {
	l := strings.ToLower(f)
	return strings.HasSuffix(l, ".html") || strings.HasSuffix(l, ".htm")
}

// serve sobe o servidor web embutido: brach serve [--porta 8000] [--dev] site.brach.html
func serve(args []string, dev bool) int {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.String("porta", "", "porta (padrão 8000, ou a variável PORT)")
	fs.StringVar(port, "port", "", "o mesmo que --porta")
	host := fs.String("host", "", "endereço (padrão: 127.0.0.1 no modo dev, todos em produção)")
	data := fs.String("dados", "", "pasta de dados (padrão: data/ ao lado do site)")
	base := fs.String("base", "", "prefixo da URL, se o site fica numa subpasta (ex.: /loja)")
	fs.BoolVar(&dev, "dev", dev, "modo de desenvolvimento: erros detalhados")
	_ = fs.Parse(reorder(args))
	file := "site.brach.html"
	if fs.NArg() > 0 {
		file = fs.Arg(0)
	}
	if *port == "" {
		*port = os.Getenv("PORT")
	}
	if *port == "" {
		*port = "8000"
	}
	if *host == "" && dev {
		*host = "127.0.0.1"
	}
	srv, err := web.New(web.Options{SiteFile: file, DataDir: *data, Dev: dev, Base: *base, AposCriar: previaAoCriar})
	if srv == nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "atenção:", err)
	}
	addr := net.JoinHostPort(*host, *port)
	shown := addr
	if *host == "" {
		shown = "localhost:" + *port
	}
	modo := "produção"
	if dev {
		modo = "desenvolvimento"
	}
	fmt.Printf("Brachidium servindo %s em http://%s%s/ (%s)\n", file, shown, *base, modo)
	fmt.Printf("Painel: http://%s%s/_admin   ·   Ctrl+C para parar\n", shown, *base)
	hs := &http.Server{Addr: addr, Handler: srv, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute}
	// ao sair, desliga a IA do Brachidium se ela foi ligada
	sinal := make(chan os.Signal, 1)
	signal.Notify(sinal, os.Interrupt, sigTerm)
	go func() { <-sinal; ialocal.Parar(); os.Exit(0) }()
	defer ialocal.Parar()
	if err := hs.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// reorder deixa as opções (--x) antes do nome do arquivo, para aceitar as duas ordens.
func reorder(args []string) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") && a != "--dev" && a != "-dev" {
				flags = append(flags, args[i+1])
				i++
			}
		} else {
			rest = append(rest, a)
		}
	}
	return append(flags, rest...)
}

// cgiMode atende um pedido CGI (hospedagem compartilhada com Apache).
// O site é o arquivo da variável BRACH_SITE ou site.brach.html (ou index.html) ao lado do executável.
func cgiMode(file string) int {
	if file == "" {
		file = os.Getenv("BRACH_SITE")
	}
	if file == "" {
		exe, _ := os.Executable()
		file = filepath.Join(filepath.Dir(exe), "site.brach.html")
		if _, err := os.Stat(file); err != nil {
			file = legado.ArquivoSite(filepath.Dir(exe))
		}
		if file == "" { // ou o index.html com a tag <brachidium>
			if idx := filepath.Join(filepath.Dir(exe), "index.html"); arquivoExiste(idx) {
				file = idx
			} else {
				file = filepath.Join(filepath.Dir(exe), "site.brach.html")
			}
		}
	}
	base := strings.TrimRight(path.Dir(os.Getenv("SCRIPT_NAME")), "/.")
	dev := os.Getenv("BRACH_DEV") == "1"
	srv, err := web.New(web.Options{SiteFile: file, Dev: dev, CGI: true, Base: base, DataDir: os.Getenv("BRACH_DATA"), AposCriar: previaAoCriar})
	if srv == nil {
		fmt.Print("Status: 500\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nBrachidium: " + err.Error() + "\n")
		return 0
	}
	if err := cgi.Serve(srv); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func checkSite(f string) int {
	site, err := web.Check(f)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("ok:", f)
	for _, p := range site.Pages {
		extra := ""
		if p.Auth {
			extra = "  (restrita)"
		}
		fmt.Printf("  página  %-24s linha %d%s\n", p.Route, p.Line, extra)
	}
	for _, a := range site.APIs {
		fmt.Printf("  api     %-6s %-17s linha %d\n", a.Method, a.Route, a.Line)
	}
	for _, fm := range site.Forms {
		var names []string
		for _, fd := range fm.Fields {
			names = append(names, fd.Name)
		}
		dest := "salva em '" + fm.Save + "'"
		if fm.Save == "" {
			dest = "chama " + fm.Run + "()"
		} else if fm.Run != "" {
			dest += " e chama " + fm.Run + "()"
		}
		if fm.Notify != "" {
			dest += " · avisa " + fm.Notify + " por e-mail"
		}
		if fm.Confirm != "" {
			dest += " · confirma por e-mail"
		}
		fmt.Printf("  form    %s · campos: %s\n", dest, strings.Join(names, ", "))
	}
	for _, d := range site.Data {
		fmt.Printf("  dados   %s\n", d.Name)
	}
	if n := len(site.Lives); n > 0 {
		fmt.Printf("  vivo    %d região(ões) <live>\n", n)
	}
	for _, c := range site.Contents {
		var names []string
		for _, f := range c.Fields {
			names = append(names, f.Name)
		}
		fmt.Printf("  conteúdo %-12s linha %d · campos: %s\n", c.Name, c.Line, strings.Join(names, ", "))
	}
	seen := map[string]bool{}
	var keys []string
	for _, e := range site.Editables {
		if !seen[e.Key] {
			seen[e.Key] = true
			keys = append(keys, e.Key)
		}
	}
	if len(keys) > 0 {
		fmt.Printf("  editável %d trecho(s): %s\n", len(keys), strings.Join(keys, ", "))
	}
	return 0
}

// previaAoCriar: quando o assistente (<brachidium>) grava o site, grava também
// a prévia que abre sem servidor, ao lado.
func previaAoCriar(site string) []string {
	out := strings.TrimSuffix(strings.TrimSuffix(site, ".html"), ".brach") + "-previa.html"
	h, _, err := gerarPrevia(site)
	if err != nil || os.WriteFile(out, []byte(h), 0o644) != nil {
		return nil
	}
	return []string{out}
}

func arquivoExiste(f string) bool {
	st, err := os.Stat(f)
	return err == nil && !st.IsDir()
}
