# 3-Brachidium

Brachidium é uma linguagem de programação de uso geral, com sintaxe clara (`let`, `fn`, `do ... end`), o operador pipe `|>` para trabalhar com dados e uma biblioteca padrão pensada para o Brasil (`money`, datas `d/m/Y`, CSV com `;`).

E tem uma coisa que nenhuma outra linguagem faz sozinha: **um arquivo HTML vira um site completo**, com páginas, banco de dados, formulários que salvam, painel administrativo, API JSON e partes da página que se atualizam ao vivo, tudo servido pelo próprio executável `brach`. Sem PHP, sem Node, sem MySQL, sem build.

```html
<page route="/" title="Mural">
  <form save="recados" success="Publicado!">
    <label>Nome <input name="autor" required maxlength="40"></label>
    <label>Recado <textarea name="texto" required maxlength="280"></textarea></label>
    <button>Publicar</button>
  </form>

  <live>   <!-- atualiza sozinho em todas as abas abertas quando alguém publica -->
    <each r in="db.all('recados', 30)">
      <p><strong>{{ r.autor }}</strong>: {{ r.texto }}</p>
    <else>
      <p>Nenhum recado ainda.</p>
    </each>
  </live>
</page>
```

```
brach dev site.brach.html
```

Isso já é um site no ar: o formulário valida no servidor as regras do próprio HTML (`required`, `type=email`, `maxlength`…), tem proteção CSRF, anti-robô e limite de envios, salva no banco embutido, aparece no painel `/_admin` (com exportação CSV e ferramenta LGPD) e a lista se atualiza ao vivo nas outras abas.

## O que o diferencia

| | PHP + WordPress | Node/Next.js | htmx / Alpine | Phoenix LiveView | **Brachidium** |
|---|---|---|---|---|---|
| Site inteiro em 1 arquivo HTML | não | não | não (só a parte do navegador) | não | **sim** |
| Linguagem própria, servidor e banco no mesmo executável | não | não | não | não | **sim** |
| Formulário valida e salva a partir do próprio HTML | plugin | não | não | não | **sim** |
| Partes da página ao vivo sem escrever JavaScript | não | não | parcial | sim | **sim (`<live>`)** |
| Painel admin, CSV e LGPD embutidos | plugins | não | não | não | **sim** |
| Tema escrito à mão e conteúdo gerenciado pelo painel (CMS), no mesmo arquivo | tema PHP + plugins | CMS separado | não | não | **sim (`<conteudo>`, `editavel`)** |
| Cliente edita os textos clicando na própria página, sem construtor visual | plugin | não | não | não | **sim** |
| Construtor visual de arrastar só nas áreas que o tema libera, com HTML limpo no servidor | plugin (no site todo) | não | não | não | **sim (GrapesJS embutido)** |
| Editores com acesso só ao conteúdo, separados dos dados dos visitantes | sim | manual | não | manual | **sim** |
| Estatísticas de visitas sem cookies, no próprio painel | plugin | serviço externo | não | não | **sim** |
| Upload de arquivos validado pelo conteúdo, apagado junto com o registro | plugin | manual | não | manual | **sim** |
| SEO automático (sitemap, prévia em redes sociais) | plugin | manual | não | não | **sim** |
| Roda em hospedagem compartilhada barata | sim | não | sim | não | **sim (CGI)** |

## Site gerenciável, com tema seu

Você escreve o tema à mão; quem cuida do site publica e troca o conteúdo sem mexer em código:

```html
<conteudo nome="artigos" titulo="Artigos">
  <label>Título <input name="titulo" required></label>
  <label>Texto <textarea name="corpo" data-editor></textarea></label>
  <label>Capa <input type="file" name="capa" accept="image/*" data-publico></label>
</conteudo>

<page route="/" title="Início">
  <h1 editavel="capa.titulo">Notícias do bairro</h1>
  <each a in="db.all('artigos')"><a href="{{ url('/artigos/' + a.slug) }}">{{ a.titulo }}</a></each>
</page>

<page route="/artigos/:slug" conteudo="artigos">
  <h1>{{ item.titulo }}</h1>
  {{ markdown(item.corpo) }}
</page>
```

No painel aparecem "Artigos" (criar, editar, rascunho ou publicado, endereço) e "Textos e menus" (com `menu-editavel="principal"` num `<nav>`, o cliente reorganiza o menu). O dono cria logins de **editores**, que cuidam só do conteúdo e não veem os dados dos visitantes. E onde o tema deixar (`construtor="home.faixa"` ou `<textarea data-construtor>`), o cliente monta blocos arrastando, no construtor visual de código aberto [GrapesJS](https://github.com/GrapesJS/grapesjs) (BSD-3-Clause), que vem embutido no `brach`. Logado, o dono clica no título da página e escreve ali mesmo. Título, prévia no WhatsApp, 404 e sitemap de cada artigo saem sozinhos. Exemplo completo: [`exemplos/revista`](exemplos/revista/site.brach.html).

**Aparência profissional sem CSS.** Todo site sai com cara de tema WordPress: sem CSS próprio, o `brach` aplica sozinho o tema Brachidium (cabeçalho com menu, rodapé, cartões, botões, formulários, tabelas, celular). Troque a cor e a fonte com `<brach-config cor="#9a5317" fonte="titulo-serifa">`, use as classes prontas (`.capa`, `.secao`, `.grade`, `.cartao`, `.botao`…) e sobrescreva o que quiser: o seu CSS sempre manda. Detalhes na seção 10.15 do [SPEC](SPEC.md).

## Instalar

Os executáveis de cada sistema são gerados pela CI a cada mudança (aba **Actions** do GitHub, artefatos da última execução). Para compilar você mesmo, precisa do Go 1.24 ou mais novo:

```
go test ./...
go build -o brach ./cmd/brach
```

| Sistema | Arquivo |
|---|---|
| Windows | `3-Brachidium.exe` (dois cliques abrem a Central; no terminal, renomeie para `brach.exe`) |
| Linux | `brach-linux-amd64` ou `brach-linux-arm64` |
| Mac (Apple Silicon) | `brach-macos-arm64` |
| Mac (Intel) | `brach-macos-amd64` |

**Devorar projetos do GitHub:** `brach devorar dono/repo` faz a IA estudar um projeto público. Ela confere a licença, faz o inventário e escreve o mapa do que aproveitar, com o crédito aos autores. O código só é copiado quando a licença deixa (MIT, BSD, Apache...). Detalhes em SPEC 10.25.

**Brachidium DB:** o banco de dados próprio (o mesmo `data/brach.db` dos sites). `brach db consulta pasta "socios onde valor > 20 ordenar nome"` aceita português ou SQL, com índices, agrupamentos e trava contra apagar tudo por engano. `brach db console`, `brach db servir` (HTTP com chave de leitura e de escrita) e `brach db copia`. Detalhes em SPEC 10.27.

**WhatsApp:** o dono manda "chegou bolo de cenoura, R$ 12" com uma foto e o item aparece no site. "acabou o bolo de cenoura" tira o item, "amanhã fecho às 14h" vira um aviso no topo e "desfazer" volta o último passo. Há um simulador em `/_admin/whatsapp` e a ligação com a API oficial da Meta. Detalhes em SPEC 10.24.

**Tipos, API e globais (ideias do Payload CMS):** em `/_admin/tipos` uma frase vira um tipo de conteúdo completo: formulário, páginas e API. Todo `<conteudo>` ganha `/api/<nome>` com filtros, ordem e páginas, e escrita com chave feita em `/_admin/api`. Também há relações entre tipos (`data-relacao`), ganchos `antes`/`depois` e `<global>` para dados do site inteiro. Detalhes em SPEC 10.23.

**Construtor de páginas:** no painel (`/_admin/paginas`), qualquer página do site pode ser montada arrastando blocos, como no Wix, sem perder o código do Brachidium (GrapesJS, BSD).

**Dois cliques** no executável do Windows perguntam, a cada uso, se você quer **criar um site** (a IA pergunta sobre o negócio e recebe logo, fotos e redes sociais) ou **programar** (editor de Brachidium e Lua com botão Rodar e a IA local que escreve e conserta o código). A **Central do Brachidium** fica a um clique: meus sites (com painel e banco de dados), criar site descrevendo o negócio, assistente com IA, modelos prontos, **Brachidium DB** (o banco próprio: consultas em português ou SQL, índices, cópia de segurança; PostgreSQL 16 sem Docker fica como opção), **Análises** (consultas e gráficos) e a IA local, tudo num arquivo só. O Brachidium fica num ícone perto do relógio, pode abrir junto com o Windows e cria um atalho na área de trabalho. Em outros sistemas: `brach central`.

No Linux/Mac: `chmod +x brach-*` e, no Mac, na primeira vez, clique com o botão direito > Abrir (o executável ainda não é assinado).

## Usar

```
brach                         modo interativo
brach programa.brach            executa um programa
brach check arquivo           verifica um programa .brach ou um site .brach.html
brach test pasta              roda os testes (*_test.brach, funções test_*)
brach disasm programa.brach     mostra o bytecode

brach criar "descrição"       monta um site completo a partir do que você escrever (veja abaixo)
brach novo meu-site           cria meu-site/site.brach.html (site de empresa pronto; --modelo blog para um blog)
brach dev site.brach.html       roda o site no computador (http://localhost:8000), erros com a linha exata
brach previa site.brach.html    cria site-previa.html: o site pronto num arquivo só, abre com dois cliques
brach serve site.brach.html     roda em produção num VPS: --porta 8000 --dados /var/lib/site --base /loja
```

## Descreva o site e o Brachidium monta

```
brach criar "escola de música chamada Sol Maior em Salvador, com blog, eventos e wiki, azul e elegante"
```

O `brach criar` entende o ramo, o nome, a cidade, a cor e o estilo, e monta um `site.brach.html` com a complexidade de um Joomla, WordPress, Backdrop ou TikiWiki: loja com carrinho, agendamento e reservas, eventos com inscrição, blog completo, wiki com `[[links]]`, fórum moderado, downloads, vagas, newsletter, painel e SEO. `com X` acrescenta, `sem X` tira e `só X` deixa só o que você pediu. Sai junto o `site-previa.html`. Detalhes na seção 10.16 da SPEC.

**Sem tela, num arquivo só:** escreva `<brachidium tipo="portal" nome="Folha do Vale" cidade="Aveiro">Portal de notícias da cidade</brachidium>` num `index.html` (o tipo pode ser `blog`, `portal`, `wiki`, `estatico` ou `auto`). O Brachidium monta o site inteiro a partir de modelos gratuitos do GitHub com licença MIT (Start Bootstrap), com banco, painel, formulários e comentários, sem reescrever o arquivo. Na Mindnet basta enviar `brach.cgi`, `.htaccess` e o `index.html`. Exemplo em `exemplos/folha-do-vale/`; detalhes na seção 10.21 da SPEC.

**Com IA:** escreva `<brachidium></brachidium>` num `index.html` e rode `brach serve index.html`. Ao abrir o site, uma tela pergunta como você quer o site, a IA escreve o conteúdo (a IA do Brachidium, que roda no próprio computador sem GPU e sem chave, baixada uma vez com `brach ia baixar` ou pela tela; o Qwen do servidor, se configurado no painel; ou o Qwen no seu navegador) e o Brachidium reescreve o arquivo inteiro com o site pronto. Cada pedido sai diferente. Dá para mandar prints do Instagram (da grade do perfil ou de posts): o Brachidium acha as fotos dentro de cada print, recorta e põe na capa e na galeria. Também dá para enviar o arquivo de dados do Instagram ("Baixar suas informações"), em que a bio e as legendas guiam o texto. Todo site sai com um atendente que responde aos visitantes. Cada site sai com um de oito visuais (editorial, noturno, vitrine, brutal, suave, mínimo, luxo ou o clássico), com fontes e ícones de verdade; dá para escolher na tela ou deixar o Brachidium sortear. Veja a seção 10.17 da SPEC.

## Colocar um site no ar

**VPS (recomendado):** copie o `brach` e o `site.brach.html` para o servidor, rode `brach serve site.brach.html --porta 8000` como serviço (systemd) e coloque um proxy com HTTPS na frente (Caddy ou Nginx). As regiões `<live>` usam Server-Sent Events, em tempo real.

**Hospedagem compartilhada (cPanel, Apache):** envie para a pasta do site o executável `brach-linux-amd64` renomeado para `brach.cgi` (permissão 755), o arquivo [`hospedagem/.htaccess`](hospedagem/.htaccess) e o seu `site.brach.html`. A hospedagem precisa permitir CGI; as regiões `<live>` consultam o servidor a cada 4 segundos.

Nos dois casos, a pasta `data/` é criada sozinha, e o painel fica em `/_admin`. No primeiro acesso, ele pede o código que está em `data/SETUP_TOKEN.txt` (só quem tem acesso aos arquivos do servidor consegue ver).

## A linguagem em um exemplo

```brach
import json
import fs

let vendas = json.decode(fs.read("vendas.json"))
let por_mes = vendas
  |> filter(fn(v) do v.status == "pago" end)
  |> group_by("mes")

for mes, itens in por_mes do
  print(mes, itens |> pluck("valor") |> sum |> money)
end
```

Textos com valores usam crases, e listas, textos e números aceitam métodos com ponto:

```brach
let nome = "Ana"
print(`Olá, {nome}! Você comprou {len(itens)} itens: {itens.map(fn(i) do i.nome end).join(", ")}.`)
```

A definição completa está em [`SPEC.md`](SPEC.md). A seção 10 descreve as tags de site (`<page>`, `{{ }}`, `<brach>`, `<each>`, `<if>`, `<data>`, `<form save|run>`, `<live>`, `<api>`, `<conteudo>`, `editavel`, `<brach-config>`), uploads, SEO, as estatísticas de visitas e o lado CMS.

## O que tem nesta pasta

- `SPEC.md`: a especificação da linguagem e do formato `.brach.html`.
- `lang/`: a implementação de referência em Go: lexer, parser, compilador para bytecode, máquina virtual e biblioteca padrão. `lang/std/cerebro.brach` é um módulo escrito na própria Brachidium. Os arquivos `lang/lua_*.go` leem e compilam Lua 5.4 para a mesma máquina virtual.
- `web/`: o lado site: leitura do `.brach.html` e tradução para Brachidium, servidor HTTP, banco de dados embutido, sessões, formulários, painel e os scripts `movimento.js`, `vivo.js` e `editar.js`.
- `cmd/brach/`: o comando `brach`.
- `exemplos/`: programas `.brach` e cinco sites completos: `exemplos/clinica` (clínica veterinária com agendamento online que recusa horário ocupado, equipe, serviços e blog), `exemplos/padaria` (loja com encomendas), `exemplos/mural` (mural ao vivo com curtidas e API), `exemplos/revista` (revista com artigos e páginas gerenciados pelo painel) e `exemplos/ascidia` (tema de blog no estilo WordPress: posts, categorias, tags, arquivo por mês e autor, post fixado, modelos de página, barra lateral com widgets, newsletter, paginação, posts relacionados).
- `hospedagem/.htaccess`: configuração para hospedagem compartilhada.
- `editor/vscode`: extensão do VS Code com as cores da sintaxe e atalhos (`.vsix` gerado pela CI).
- `testdata/`: programas com a saída esperada, usados nos testes automáticos. Em `testdata/lua`, a saída esperada foi gerada pelo Lua 5.4 oficial.
- `exemplos/lua/`: programas em Lua que rodam no `brach`.
- `LICENCA-LUA.txt`: crédito e licença MIT do Lua.
- `LICENCA-DEPTH-ANYTHING.txt`: passeio 3D sem GPU (Depth Anything V2 Small, Apache 2.0), rodado no processador pelo pacote `rede` (executor de ONNX em Go).
- `LICENCA-LINGBOT.txt`: passeio vivo com `brach mundo` e `mundo()` (LingBot-World, da Robbyant, Apache 2.0, servido pelo SGLang).
- `LICENCA-ECHARTS.txt`: gráficos com `grafico()` (Apache ECharts, Apache 2.0). `LICENCA-HILO.txt`: roleta, raspadinha e memória com `jogo()` (Hilo, da Alibaba, MIT).
- `LICENCA-FONTES.txt`: fontes dos visuais (Fontsource, SIL OFL 1.1). `icones/LICENSE-lucide.txt`: ícones do Lucide (ISC).

## Desempenho

Na mesma máquina, `fib(30)` recursivo leva cerca de 0,2 s, na mesma faixa do Python 3. Uma página típica de site é gerada em poucos milissegundos.

## Lua 5.4 dentro do Brachidium

`brach programa.lua` roda Lua 5.4 na mesma máquina virtual do Brachidium, com a biblioteca padrão do Lua (string com padrões, table, math, os, io, utf8, coroutine, require). No Brachidium, `import "util.lua" as util` usa código Lua direto; no Lua, a tabela `brach` dá acesso às funções do Brachidium. O Brachidium também ganhou do Lua as metatabelas (`setmetatable`, classes com `obj:metodo()`), as corrotinas e os padrões de texto (`match`, `gmatch`, `gsub`). Exemplo: `brach exemplos/lua/jogo_da_velha.lua`. Implementação própria em Go, sem código C do Lua; crédito MIT em `LICENCA-LUA.txt`. Detalhes na SPEC, seção 11.

## Nível WordPress

Todo site com `<conteudo>` ganha histórico de versões, lixeira, publicação agendada, biblioteca de mídia e cópia de segurança no painel. No tema, `{{ comentarios() }}` abre comentários com moderação, `buscar(termo)` faz a busca do site e `/feed.xml` sai sozinho. Detalhes na SPEC, seção 10.13.

## IA com Qwen

Cinco frameworks com nomes de espécies de *Brachidium*, todos usando o Qwen (nuvem da Alibaba ou servidor próprio com Ollama): **lowii** (atendente do site), **rajah** (escreve e resume), **ampullaria** (classifica e extrai dados), **villosa** (traduz) e **truncata** (modera comentários). A chave fica no painel, em IA. Detalhes na SPEC, seção 10.14.

## E-mail

`<form save="pedidos" avisar="contato@empresa.com.br" confirmar="Recebemos!">` avisa o dono e responde para quem enviou; no código, `enviar_email({para:, assunto:, texto:, html:})`. Sai pelo SMTP configurado no painel ou pelo `sendmail` da hospedagem, sem configurar nada no cPanel. No computador, fica guardado em `data/emails/`. Detalhes na SPEC, seção 10.12.

## Próximos passos

Login de visitantes, gerenciador de pacotes, `brach fmt`, extensão para VS Code e o módulo `mosca` (simulação do conectoma da Drosophila com dados públicos do hemibrain da Janelia, CC BY 4.0; sem dados do FlyWire).
