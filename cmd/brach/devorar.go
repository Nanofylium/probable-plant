package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Nanofylium/probable-plant/devorar"
	"github.com/Nanofylium/probable-plant/ialocal"
)

// brach devorar dono/repositório: a IA do 3-Brachidium estuda um projeto do
// GitHub e escreve a digestão (crédito, licença, inventário e mapa do que
// aproveitar). O código só é copiado quando a licença deixa.
func devorarCmd(args []string) int {
	pasta, alvo, soIdeias, semIA := "Devorados", "", false, false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--pasta" && i+1 < len(args):
			i++
			pasta = args[i]
		case a == "--so-ideias" || a == "--só-ideias":
			soIdeias = true
		case a == "--sem-ia":
			semIA = true
		case strings.HasPrefix(a, "-"):
			fmt.Fprintln(os.Stderr, "opção desconhecida:", a)
			return 2
		default:
			alvo = a
		}
	}
	if alvo == "" {
		fmt.Fprintln(os.Stderr, "uso: brach devorar dono/repositório [--pasta Devorados] [--so-ideias] [--sem-ia]")
		return 2
	}
	o := devorar.Opcoes{Pasta: pasta, SoIdeias: soIdeias, Passo: func(m string) { fmt.Println("·", m) }}
	if !semIA {
		o.IA = iaDevorar()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	d, err := devorar.Devorar(ctx, alvo, o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		return 1
	}
	fmt.Printf("\n%s devorado: %d arquivos, %d linhas.\n", d.Repo, d.Arquivos, d.Linhas)
	fmt.Printf("Licença %s: %s.\n", nzStr(d.Licenca, "nenhuma"), d.Explicacao)
	if d.Copiado {
		fmt.Println("Código copiado em", d.Pasta+"/fonte, com o crédito em CREDITO.md.")
	} else {
		fmt.Println("Código não copiado (só as ideias).")
	}
	quem := "por regras"
	if d.MapaPorIA {
		quem = "pela IA"
	}
	fmt.Printf("Mapa do que aproveitar (%s): %s/MAPA.md\n", quem, d.Pasta)
	return 0
}

func nzStr(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// iaDevorar: a IA com chave (BRACH_IA_URL, BRACH_IA_CHAVE, BRACH_IA_MODELO; Qwen por
// padrão) ou, sem chave, a IA local do Brachidium se estiver baixada.
func iaDevorar() func(context.Context, string, string) (string, error) {
	if chave := os.Getenv("BRACH_IA_CHAVE"); chave != "" || os.Getenv("BRACH_IA_URL") != "" {
		u := strings.TrimRight(nzStr(os.Getenv("BRACH_IA_URL"), "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"), "/")
		modelo := nzStr(os.Getenv("BRACH_IA_MODELO"), "qwen-plus")
		return func(ctx context.Context, sis, p string) (string, error) {
			return chatOpenAI(ctx, u, chave, modelo, sis, p)
		}
	}
	if f := ialocal.Ver().Fase; f == "pronto" || f == "ligado" {
		fmt.Println("· usando a IA local (Granite); pode levar alguns minutos")
		return func(ctx context.Context, sis, p string) (string, error) {
			return iaChat(ctx, []map[string]string{{"role": "system", "content": sis}, {"role": "user", "content": p}}, 900)
		}
	}
	fmt.Println("· sem IA configurada: o mapa sai por regras (defina BRACH_IA_CHAVE ou rode brach ia baixar)")
	return nil
}

func chatOpenAI(ctx context.Context, u, chave, modelo, sis, p string) (string, error) {
	corpo, _ := json.Marshal(map[string]any{"model": modelo, "max_tokens": 1500, "temperature": 0.3,
		"messages": []map[string]string{{"role": "system", "content": sis}, {"role": "user", "content": p}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u+"/chat/completions", bytes.NewReader(corpo))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if chave != "" {
		req.Header.Set("Authorization", "Bearer "+chave)
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	var out struct {
		Choices []struct {
			Message struct{ Content string } `json:"message"`
		} `json:"choices"`
	}
	b, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if r.StatusCode != 200 || json.Unmarshal(b, &out) != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("a IA respondeu %d", r.StatusCode)
	}
	return out.Choices[0].Message.Content, nil
}
