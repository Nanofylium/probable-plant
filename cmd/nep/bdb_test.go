package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Nanofylium/probable-plant/web"
)

func TestServidorBrachidium(t *testing.T) {
	st, err := abrirBDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	leitura, escrita, err := novasChaves(st)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(st.Meta("bdb:chave-escrita"), escrita) {
		t.Fatal("chave guardada em texto puro")
	}
	srv := httptest.NewServer(handlerBDB(st))
	defer srv.Close()
	pedir := func(chave, q string) (int, web.Resultado, string) {
		req, _ := http.NewRequest("POST", srv.URL+"/consulta", strings.NewReader(`{"consulta":`+jsonStr(q)+`}`))
		if chave != "" {
			req.Header.Set("Authorization", "Bearer "+chave)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var r web.Resultado
		var raw map[string]any
		dec := json.NewDecoder(res.Body)
		_ = dec.Decode(&raw)
		b, _ := json.Marshal(raw)
		_ = json.Unmarshal(b, &r)
		return res.StatusCode, r, string(b)
	}
	if c, _, _ := pedir("", "colecoes"); c != 401 {
		t.Fatalf("sem chave: %d", c)
	}
	if c, _, _ := pedir("errada", "colecoes"); c != 401 {
		t.Fatalf("chave errada: %d", c)
	}
	if c, _, b := pedir(leitura, `inserir em notas {"t": 1}`); c != 400 || !strings.Contains(b, "leitura") {
		t.Fatalf("leitura escreveu: %d %s", c, b)
	}
	if c, r, b := pedir(escrita, `inserir em notas {"t": 1}`); c != 200 || r.Afetou != 1 {
		t.Fatalf("escrita: %d %s", c, b)
	}
	if c, r, b := pedir(leitura, `contar notas`); c != 200 || r.Linhas[0][0].(float64) != 1 {
		t.Fatalf("contar: %d %s", c, b)
	}
}

func jsonStr(s string) string { b, _ := json.Marshal(s); return string(b) }
