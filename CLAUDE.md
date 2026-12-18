# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

**Identificador em inglês, texto em português.** Nome de função, tipo, campo, variável, arquivo e teste é escrito em inglês (o repositório é público e serve de portfólio). Tudo que um humano lê continua em português: comentários, mensagens de erro, textos da tela, as flags de linha de comando (`--tela`, `--todas`), os **valores** das constantes (`IssueExpired = "Certificado Vencido"`) e as **tags JSON**.

⚠️ Tag JSON não se renomeia junto com o campo. As tags do `Config` apontam para o `config.json` em disco e as do `Task` alimentam o JavaScript da página — mexer nelas não dá erro de compilação, o programa sobe com os padrões e a tela nunca sai de "Baixando...".

## Comandos

```bash
go build .                              # compilar para desenvolver (com console)
go test ./...                           # todos os testes
go test -run TestExtractPassword        # um teste só

# o binário que o auxiliar recebe: sem janela preta
go build -ldflags="-H=windowsgui" -o portalnacional.exe .

go run .                                # sem argumento = a tela (é onde o duplo clique cai)
go run . --tela                         # idem, explícito
go run . --segundo-plano                # a tela sem abrir o navegador (é o que o Windows chama no login)
go run . --scan                         # lista os certificados encontrados
go run . --cert <raiz8>                 # mostra o certificado de uma raiz
go run . --empresa <raiz8> [cnpj14...]  # baixa uma empresa; sem cnpj, usa os da lista (empresas.json)
go run . --todas [limite]               # todas as empresas da lista; limite corta a lista
go run . --resetar <raiz8|cnpj14>       # apaga o ponteiro; a próxima execução rebaixa tudo
go run . <arquivo.pfx> <senha> [cnpj14] # modo direto, sem CSV
```

⚠️ **O `.exe` de release não serve para linha de comando.** `-H=windowsgui` produz um binário sem saída padrão: `--scan`, `--todas` e `--cert` rodariam sem imprimir nada. Use `go run .` para esses — ele compila sem a flag e mantém o terminal.

A tela embute o HTML no binário, então **mudança na página exige recompilar e reiniciar** — o processo antigo continua servindo a versão velha. E como o executável fica travado enquanto roda, o `go build` renomeia o antigo para `portalnacional.exe~` em vez de falhar; esse arquivo é lixo, pode apagar (e já causou confusão: com as extensões escondidas no Explorer, ele parece o programa e o duplo clique nele não faz nada).

`--empresa <raiz8> <cnpj14>` é o modo de teste mais útil: pula a lista e baixa um CNPJ só.

O programa decide o que baixar **só pelo ponteiro, nunca olhando o disco** — apagar XMLs sem apagar o ponteiro deixa as notas inalcançáveis, e o `--resetar` é o que desfaz isso. Ele aceita raiz de 8 dígitos (pega todos os estabelecimentos) ou o CNPJ completo, porque a raiz é o começo do CNPJ e um `strings.HasPrefix` atende os dois casos.

## Arquitetura

Package `main` único, arquivos divididos por assunto: `adn.go` (HTTP e API), `certificate.go` (.pfx e mTLS), `windowscert.go` (certificado ligado no Windows pelo CertiSeguro), `clients.go` (CSV), `catalog.go` (a lista de empresas, `empresas.json`), `branches.go` (acha as filiais no ADN), `config.go`, `download.go` (orquestração e gravação), `regroup.go` (move as notas antigas para o mês de emissão), `review.go` (notas para conferir no SCI), `consult.go` (consulta ao ADN sem gravar), `note.go` (a página de uma nota, com o `note.html`), `state.go` (ponteiro), `main.go` (modos de linha de comando), `web.go` (as rotas e o servidor), `autostart.go` (subir com o Windows), `update.go` (se trocar pela versão da pasta compartilhada), `page.html` (a página, embutida no binário via `//go:embed`), `tasks.go` (downloads em segundo plano).

Em 12/2026 existiu um modo "um Portal por pessoa" para a área de trabalho remota (VOE), com porta livre avisada ao doctracker. Foi tirado porque o CertiSeguro não vai para o VOE; está no histórico do git (commit `a4d8fea`) se um dia voltar.

**Um package só é de propósito** — pasta em Go existe para criar package novo, e 1.500 linhas não pedem isso. Só os arquivos que não são Go moram em pasta: `assets/` (as imagens embutidas via `//go:embed assets/...`) e `docs/` (`swagger.json` e o print da tela usado no README). Os `.exemplo` ficam na raiz porque documentam formato.

### A interface web

Alvo final do projeto: os auxiliares contábeis operam por tela, não por linha de comando. `serveWeb` abre a lista de empresas (`openCatalog`) **uma vez na subida** — a busca das empresas acontece no navegador, não no servidor.

O download não pode responder na mesma requisição: a primeira carga de uma empresa leva minutos e o navegador desiste antes. Então `/baixar` dispara uma **goroutine** e responde na hora; a página pergunta `/status` a cada 2s. O estado fica num `map[raiz]*Task` protegido por mutex, e `readTask` devolve **cópia**, nunca o ponteiro.

**O mês de emissão escolhido na tela** (padrão: mês anterior; no código e na URL ainda se chama `competence`/`competencia`) não muda o que é baixado — o ADN só entrega por NSU, então o download traz tudo o que chegou. Ela só decide qual pasta contar e abrir: `/mes` devolve tomadas e prestadas de cada estabelecimento naquele mês, `/abrir` abre a pasta do mês, e ao fim do download abre sozinha a pasta do mês quando a empresa tem um CNPJ só. As duas rotas usam a pasta guardada na `Task` (o nome vem do certificado, não do CSV), então só respondem depois de um download ou de um Consultar na sessão. O caminho é sempre montado no servidor, e a competência passa por `validCompetence` — a página nunca manda um caminho para o Explorer abrir.

**Valor total do mês** (`totals.go`): `/mes` também soma o `vServ` (valor do serviço, não o líquido) de tomadas e prestadas, em centavos. Nota cancelada ou substituída fica fora do valor mas continua na contagem, e a tela diz quantas. Se alguma nota não pôde ser lida, a tela mostra "Valor indisponível" em vez de uma soma parcial. Com mais de um CNPJ aparece a linha Total.

**Notas para conferir** (`review.go`, rota `/conferir`): o painel do mês lista as notas cuja competência e emissão caem em meses diferentes, quando um dos dois é o mês escolhido. São as candidatas a estar no mês errado no SCI; o programa não lê o SCI, só aponta. Varre as pastas do mês escolhido em diante, e dá erro em vez de lista incompleta se falta o `.por-emissao`. A página separa por estabelecimento (a faixa Matriz/Filial só aparece com mais de um CNPJ) e, dentro dele, por par de meses: a etiqueta verde é o da emissão (o certo), a amarela é o da competência (onde procurar se não achar). O painel é minimalista a pedido: poucas palavras, sem caixas e sem instruções, porque os auxiliares já sabem usar. Só aparece depois de um download que terminou em `pronto` ou do botão **Consultar**: com pendência a `Task` fica sem pasta e `/mes` e `/conferir` respondem 404.

**Clicar na nota** (`note.go`, `note.html`, rota `/nota`): abre em outra aba uma página montada do XML salvo (ou da memória da consulta), com Imprimir e Baixar XML. Não é o DANFSe oficial. Avisa "Cancelada" quando há evento de cancelamento ou substituição em `_eventos`. A chave precisa ter 50 dígitos (`validKey`), porque vira nome de arquivo.

**Consultar sem baixar** (`consult.go`, rota `POST /consultar`): junta o que está no disco com o que o ADN tem depois do ponteiro, lido **só na memória** (`RemoteNotes`, dentro da `Task`). Não grava XML e não avança o ponteiro; o próximo Baixar traz essas notas normalmente. Só guarda o conteúdo das notas divergentes, do resto só a contagem. CNPJ sem pasta no disco é lido desde o NSU 0. Roda em goroutine e conta como busca: `reserveTask` só deixa uma por vez, download ou consulta. Sem certificado válido ou com falha no ADN, mostra o que está salvo com `aviso` "Incompleto: ..."; não tire esse aviso, porque sem ele o mês parcial parece completo (já aconteceu). A pasta é achada pelo sufixo `_<raiz8>` (`savedFolder`, que roda o `regroupByIssueMonth`); com mais de uma, dá erro. Na página, só o botão **Baixar** dispara download; a linha da empresa não é clicável, porque errar o Consultar por pouco baixava.

**Tema claro é o padrão**, mesmo com o Windows no escuro. O botão do cabeçalho grava `tema` no `localStorage` e liga `data-tema="escuro"` no `<html>`; as cores do escuro moram em `:root[data-tema="escuro"]`. O `color-scheme: only light` está lá para o Chrome não escurecer a página sozinho.

**Um download por vez, de propósito** (`startDownload` recusa se houver outro rodando): o `nsu.json` é um arquivo só, e dois downloads simultâneos sobrescreveriam o ponteiro um do outro. Impedir é mais barato que administrar.

O HTML/CSS/JS vive no `page.html`, embutido no binário na compilação (`//go:embed page.html`). Até 20/08/2026 ele morava numa string crua do Go, o que proibia crase no JavaScript; essa restrição acabou — template literal pode.

⚠️ `hidden` não funciona em elemento com `display` declarado. Toda vez que o JS usar `hidden`, precisa da regra `[hidden] { display: none; }` junto — já pegou o `li` da lista e o botão de limpar a busca.

`serveWeb` separa `net.Listen` de `http.Serve` de propósito: a porta precisa estar aceitando **antes** de o navegador ser chamado, senão a página abre em "não foi possível conectar". Abrir o navegador (`openBrowser`, via `rundll32`) é conveniência — se falhar, só registra no log e o servidor continua.

**Instância única.** Se o `Listen` falha, o programa abre um `net.DialTimeout` no mesmo endereço para saber se **já tem instância no ar**: se alguém responde, ele manda o navegador abrir a tela viva e devolve `nil` — encerra em silêncio, sem caixa de erro. ⚠️ Não decida isso pelo código do erro: no Windows volta `WSAEADDRINUSE` (10048), que **não casa** com `syscall.EADDRINUSE` num `errors.Is`, e sobraria comparar texto de mensagem, que quebra calado. Efeito colateral conhecido: se **outro** programa estiver na 8080, a tela que abre é a dele.

### O executável que o auxiliar recebe

Duplo clique sem argumento cai na tela. Como o binário de release é linkado com `-H=windowsgui`, **não existe console**, e isso muda três coisas:

- **O log vai para arquivo.** `startLog` abre `portalnacional.log` ao lado do executável (`besideExe`) e escreve nele **e** na saída padrão (`fileAndScreen`). É a única testemunha do que aconteceu na máquina do auxiliar. ⚠️ Sob `go run .`, `os.Executable()` aponta para a pasta temporária do Go, que é apagada no fim — nessa hora o log é o terminal, não o arquivo.
- **Erro de subida vira caixa do Windows.** `fatal` registra no log e chama `showError` (`MessageBoxW` via `syscall`), senão a falha seria invisível.
- **O `config.json` é procurado ao lado do exe** (`findConfig`), com queda para o caminho relativo, que é o que mantém o `go run .` funcionando no repositório.

**Sobe sozinho com o Windows.** Nasceu para o link `http://localhost:8090` do menu do doctracker, que caía no vazio com o exe fora do ar; o link saiu do menu em 12/2026, mas subir sozinho continua poupando o duplo clique. Por isso, toda vez que a tela sobe, `registerAutostart` grava `"<exe>" --segundo-plano` em `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` (via `RegSetKeyValueW`, sem dependência nova). `--segundo-plano` sobe o servidor **sem abrir aba**, e se já houver instância sai em silêncio. Na primeira subida, quando ainda não há `empresas.json`, ele espera até 3 min o Drive montar para importar o CSV (`waitForDrive`), senão o login mostraria caixa de erro. `isTemporaryBuild` pula o registro sob `go run` e em pasta temporária, para não deixar o Windows apontando para um exe que some. Para desfazer: apagar o valor `PortalNacional` dessa chave.

**Atualiza sozinho.** Com `atualizacaoExe` preenchido no `config.json` (caminho de um `portalnacional.exe` numa pasta compartilhada), `watchForUpdates` confere esse arquivo na subida e a cada hora. Se o conteúdo for diferente do exe em uso, `applyUpdate` grava como `.novo`, renomeia o atual para `.antigo` (Windows deixa renomear exe em uso, não sobrescrever), põe o novo no lugar e `restart` sobe a versão nova com `--segundo-plano`. Proteções: só aplica arquivo modificado há mais de 2 min (`updateSettleTime` — o Drive pode estar no meio da cópia), recusa o que não começa com `MZ` ou tem menos de 1 MB, lê duas vezes e exige as duas iguais, e não troca durante um download. A versão nova herda `PORTALNACIONAL_ATUALIZADO=1` e, só nesse caso, insiste no `Listen` por até 15s enquanto a antiga solta a porta — sem isso ela acharia que "já tem instância no ar" e sairia. Compara por conteúdo, não por versão: o arquivo da pasta compartilhada é a fonte da verdade, inclusive para voltar atrás. Campo vazio desliga; `go run` e pasta temporária também (`isTemporaryBuild`). ⚠️ Copiar o exe para essa pasta é publicar para **todas** as máquinas que a usam: rode os testes e guarde o exe anterior antes. Voltar o exe não devolve notas que a versão nova já moveu de pasta. Máquina que não atualiza pode estar com o `config.json` sem o campo.

**O programa não tem como ser encerrado, e isso é decisão.** Ele sobe e fica no ar, como um serviço — fechar a aba não desliga nada, porque navegador e servidor são processos separados. Botão "Encerrar" na página e heartbeat foram propostos e recusados: não é o padrão e custa complexidade. Desligar é tarefa de quem administra a máquina.

### O modelo NSU — o conceito que explica o resto

O ADN não aceita consulta por data. É uma **caixa postal numerada**: cada documento destinado a um CNPJ ganha um NSU sequencial, e a única operação é *"me dê o que chegou depois do NSU X"* (`GET /contribuintes/DFe/{NSU}?cnpjConsulta=`).

Três consequências que orientam o código todo:

- **O ponteiro é por CNPJ, não por certificado.** Cada estabelecimento tem caixa e numeração próprias — uma matriz com 3 filiais são 4 ponteiros independentes.
- **O certificado da matriz baixa as filiais** via `cnpjConsulta`. O e-CNPJ representa a pessoa jurídica inteira. É a razão de o projeto existir.
- **Emitidas e recebidas vêm no mesmo fluxo**, misturadas com eventos. Não há filtro. Para separar, compare o CNPJ do prestador (dígitos 10 a 23 da chave de acesso) com o CNPJ consultado.

### Certificados

- **Em 12/2026 o escritório trocou a pasta de `.pfx` pelo CertiSeguro.** A pessoa faz login nele e liga uma empresa, e só o certificado dela aparece em `CurrentUser\My`, com chave não exportável. `activeCertificate` (`windowscert.go`) acha o da raiz pedida e `windowsKey` assina via `NCryptSignHash`, sem copiar a chave. `clientForRoot` tenta o Windows primeiro e depois a pasta de `.pfx`, se ainda existir; sem nenhum dos dois, a pendência é "Ligue no CertiSeguro". Como só uma empresa fica ligada por vez, o `--todas` só baixa a que estiver ligada. Não tente exportar a chave nem contornar o CertiSeguro. `--scan` e `--cert` olham só a pasta.
- **A empresa ligada aparece no topo** (`activeCompanies`, rota `/ativa`, JS `marcarLigadas`): a página pergunta a cada 3s quais e-CNPJ estão no repositório do Windows, marca em verde "ligada" e sobe para o topo. **Cliente novo entra sozinho:** se a raiz não está na lista, `Catalog.add` inclui a empresa com o nome do certificado e só o CNPJ dele, grava no `empresas.json`, e o JS `incluirEmpresa` cria a linha com a etiqueta "nova". A que já está na lista sempre ganha da do certificado. Ligar outra no CertiSeguro reordena sozinho, sem F5; desligar devolve a ordem original. `activeCompanies` lê só o nome do certificado, não a chave, então não dispara 2FA. A reordenação é pulada enquanto há download ou consulta rodando (`data-ocupado="sim"`), para não mexer na linha no meio da ação. Múltiplos Certificados do CertiSeguro não foi liberado pelo fornecedor, então em geral só uma fica ligada por vez.
- **As filiais são achadas no ADN, não no CSV** (`branches.go`). O certificado só traz o CNPJ dele e o ADN não lista filiais, então `discoverBranches` monta 0001, 0002, 0003... com os dígitos verificadores e pergunta o NSU 0 de cada um com `cnpjConsulta`; tendo documento, é filial. Para depois de 10 números vazios seguidos além da maior conhecida (folga para filial fechada no meio). CNPJ que não existe e filial sem nota respondem igual (`NENHUM_DOCUMENTO_LOCALIZADO`), então filial sem nota não entra, e não faz falta. Erro (queda, 429, E999) **não** é "não existe": a busca para e não anota a hora, para tentar de novo. `refreshBranches` roda no começo de Baixar, Consultar, `--todas` e `--empresa`, no máximo uma vez por dia por empresa, e só com a empresa ligada; nunca tira um CNPJ da lista. Validado em 18/12/2026 contra o CSV em duas empresas: 5 de 5 estabelecimentos achados, inclusive depois de um número pulado, nenhum a mais, cerca de 45 ms por número vazio.
- Em 18/12/2026 o ADN derrubava a conexão de forma intermitente logo depois do certificado (`wsarecv`, no Chrome `ERR_CONNECTION_RESET`), em TLS 1.2 e 1.3 igualmente. A causa não foi identificada; quem cobre é a repetição de `fetchBatchWithRetry`.
- O certificado pode vir como `.pfx` **ou `.p12`** — é o mesmo formato PKCS#12, só muda a extensão. `isCertificateFile` aceita os dois; antes só `.pfx` era lido e a tela acusava "Sem certificado" com o `.p12` válido na pasta.
- `extractPasswordFromFilename` cobre os formatos de nome de arquivo aceitos; os casos estão em `main_test.go`, com dados inventados — acrescente lá antes de mexer na função.
- Certificados ICP-Brasil vêm em **BER** e o Go só lê **DER**. `loadCertificate` tenta ler direto, cai para um cache em `convertidosDir` e, em último caso, reconverte chamando **`pwsh`** (PowerShell 7 — `powershell.exe` 5.1 não serve). Conversão em Go puro foi tentada e falhou; não repita.
- Quando existe **mais de um `.pfx` para a mesma raiz** (renovação: o antigo fica na pasta ao lado do novo), `findCertificate` fica com o de **modificação mais recente** e registra no log quantos achou. Antes ele pegava o primeiro em ordem alfabética, o que podia escolher o vencido e a tela acusar "Certificado vencido" com um certificado válido do lado.
- Nunca coloque a senha em mensagem de erro.

### Estado

`NSUState` é um `map[cnpj]nsu` em JSON. Gravado **a cada lote** com escrita atômica (temp + rename). Se a gravação falhar, `ErrStateNotSaved` **aborta a execução inteira de propósito** — continuar sem conseguir registrar onde parou causa perda ou reprocessamento.

### Saída em disco

```
<xmlBaseDir>/<NOME>_<raiz8>/<cnpj14>/<AAAA-MM>/tomadas/<chave>.xml
<xmlBaseDir>/<NOME>_<raiz8>/<cnpj14>/<AAAA-MM>/prestadas/<chave>.xml
<xmlBaseDir>/<NOME>_<raiz8>/<cnpj14>/_eventos/<chave>-<nsu>.xml
```

O mês vem de `<dhProc>` (**emissão da NFS-e**, a data que o DANFSe mostra), formato `AAAA-MM` para ordenar no Explorer. Sem `dhProc`, cai em `sem-data`. Entre 06/11 e 02/12/2026 vinha de `<dCompet>`, e voltou porque o escritório confere por emissão: num cliente, novembro tinha 43 notas por competência e 55 por emissão, igual ao sistema usado na comparação. `regroupByIssueMonth` (`regroup.go`) roda no começo de `downloadCNPJ` e move as notas já baixadas para o mês de emissão; ao terminar sem falha grava `.por-emissao` na pasta do CNPJ, para não reler tudo a cada download. Se falhar (arquivo aberto), só registra no log e tenta no próximo.

`serviceDirection` separa `tomadas` de `prestadas` comparando o CNPJ do prestador (dígitos 10 a 23 da chave) com o CNPJ consultado. Eventos levam o NSU no nome porque **chegam com a mesma `ChaveAcesso` da nota**.

A regra que monta `<NOME>_<raiz8>` mora só em `companyFolder`: `downloadCNPJ` grava nela e `downloadRoot` devolve o mesmo caminho em `Result.Folder`, que é a pasta que a tela abre.

⚠️ Mudar o layout não move o que já está no disco, e o ponteiro não rebaixa sozinho. Por isso, na subida, `retireOldLayout` procura XML solto direto na pasta do mês (`<cnpj>/<AAAA-MM>/*.xml`, a marca do formato antigo). Achando, renomeia `xmlBaseDir` para `<xmlBaseDir>-antigo-<data_hora>` — o `nsu.json` vai junto quando mora dentro dela, senão é renomeado à parte — e o programa começa do zero no formato novo. Não usa arquivo marcador: decide pelo conteúdo, então pasta vazia ou já no formato novo nunca é tocada. Se o rename falhar (janela do Explorer aberta dentro da pasta), `fatal` mostra a caixa de erro em vez de seguir e misturar formatos. Foi o que reduziu a atualização da máquina do auxiliar a "fechar o programa e copiar o exe". Se um dia o layout mudar de novo, esta detecção precisa mudar junto. A troca de competência para emissão não passa por aqui: a estrutura é a mesma, só muda o mês, e quem cuida é `regroupByIssueMonth`.

### Configuração

`config.json` (fora do versionamento). Campos vazios acionam os padrões em `applyDefaults`, que também **cria as pastas**: `~/Documents/NFSE` e `~/Documents/NFSE/_controle/nsu.json`. É o que permite rodar numa máquina nova sem configurar nada.

`applyDefaults` também passa `certificadosDir`, `convertidosDir` e `clientesCSV` por `resolveDriveLetter`: se o caminho não existe e parece `X:\...`, ele refaz o teste trocando a letra por cada uma de C a Z e fica com a primeira que existir. Existe porque a letra de drive de nuvem/rede **muda de máquina para máquina** (e às vezes na mesma máquina, depois de reconectar), e o mesmo `config.json` é copiado para todas. Não achando nada, devolve o caminho original — assim a mensagem de erro continua mostrando o que a pessoa escreveu.

**A lista de empresas é o `empresas.json`**, na pasta do `nsu.json` (local, nunca no Drive). Desde 18/12/2026 o `Clientes.csv` é lido **uma vez só**: `openCatalog` importa ele quando o `empresas.json` ainda não existe e daí em diante não lê mais, porque ninguém vai manter o CSV. A lista cresce sozinha pelo CertiSeguro (empresa nova) e pelo ADN (filiais). Apagar o `empresas.json` refaz a importação do CSV, se ele ainda existir. Tags JSON do `Company` são o formato desse arquivo: não renomeie. Uma `Company` que está no `Catalog` não é alterada no lugar (o download pode estar lendo): `addBranches` troca por uma cópia.

O `clientes.exemplo.csv` (versionado) documenta o formato do CSV importado: separador `;`, a primeira linha é cabeçalho e é ignorada, CNPJ na coluna 2 e nome na coluna 3. Empresas com a mesma raiz de 8 dígitos viram **um grupo só**, e o nome do grupo é o da matriz (`0001`) — `cleanName` corta os sufixos `" - MATRIZ"` e `" - FILIAL"` do cadastro.

⚠️ `TestLoadCompanies` lê esse arquivo de verdade e confere números fixos (10 linhas → 8 grupos, 3 estabelecimentos na raiz `33333333`). Mexeu no exemplo, ajuste o teste.

## Restrições que já custaram caro

1. **`estadoPath` nunca no Google Drive.** O drive virtual não substitui arquivo existente; o `os.Rename` falha e derruba o programa (acontecia por volta do lote 11). Estado é arquivo de trabalho — disco local.
2. **Gravar XML direto no Drive não é confiável.** Já produziu `0 falhas` com nada chegando ao destino: o Windows aceita a gravação e o cliente do Google falha depois, em silêncio, desviando arquivos para `Meu Drive` e criando pastas duplicadas de mesmo nome. Provado em 13/08/2026: mesmo código, destino local, 12.476/12.476 e uma pasta só.
3. **A pausa entre lotes é 1s — medida, não chutada.** Constante `pauseBetweenBatches` no `download.go`. Com 500ms o ADN devolve 429 na segunda requisição; com 1s rodam 13 lotes seguidos sem nenhum. A busca em si leva 0,2–0,4s, então o gargalo é a pausa e não a rede. Descer abaixo de 1s economiza poucos segundos e um único 429 custa 5s de backoff (que dobra, até 6 tentativas) — não compensa. O valor anterior era 2s, escolhido com folga logo depois de o 500ms falhar, e nunca tinha sido medido.
4. **Lote = 50, fixo pelo servidor.** O parâmetro `lote` do swagger é **booleano** (lote sim/não), não tamanho. Não existe página de 100.
5. **`MkdirAll` uma vez por pasta, não por arquivo.** Já foram 12.456 chamadas numa execução. `writeWithRetries` recebe um `map[string]bool`; o `delete` após falha força recriar (o Drive some com pastas).
6. **`savedCount` conta gravações, não arquivos.** Documentos com a mesma `ChaveAcesso` sobrescrevem — 53 salvos podem virar 51 arquivos. Qualquer conferência que compare os dois números direto dá alarme falso.
7. **Na dúvida entre repetir e pular um NSU, repita.** Arquivo é sobrescrito; nota pulada some para sempre. O ponteiro só avança quando o lote inteiro gravou (`writeFailures == 0`).
8. **Pendência não é erro.** `downloadRoot` devolve `err == nil` **com um `Issue` dentro** quando o certificado está vencido, não abre ou não existe. É de propósito: no `--todas`, uma empresa quebrada não pode parar as outras 236. Quem consome o resultado precisa checar `len(result.Issues) > 0`, não só o `err`. Isso já causou bug — a tela mostrava pílula **verde** "Nada novo" para certificado vencido.
9. **`E999` do ADN pode ser instabilidade.** Em 02/12/2026 uma consulta deu timeout, a repetição voltou `400` com `E999 - Erro não catalogado`, e um minuto depois a mesma consulta funcionou. `fetchBatchWithRetry` repete em falha de rede, 429 e 5xx, mas desiste na hora em 400, então hoje o auxiliar precisa clicar de novo.

## Dado de cliente nunca entra no repositório

O repositório é **público**. Teste, exemplo, README e print usam só dados inventados: nenhuma razão social, CNPJ, nome de pessoa ou senha real.

Ao escrever teste, exemplo, README ou tirar print da tela, use dados inventados. Para fotografar a interface, aponte o `clientesCSV` para o `clientes.exemplo.csv` antes, e devolva depois.

## README

O `README.md` é público e serve de portfólio — mantenha ele em dia quando mudar comandos, estrutura de saída ou configuração. **Nunca cite nome de cliente, CNPJ real, caminho de rede do escritório ou IP interno lá.**
