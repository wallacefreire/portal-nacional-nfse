# Portal Nacional NFS-e

Programa em Go que baixa os XMLs de NFS-e (Nota Fiscal de Serviço eletrônica) do **Ambiente de Dados Nacional (ADN)**, usando certificado digital A1 para autenticar.

A única dependência externa é a biblioteca que lê certificados PKCS#12. A interface web usa apenas a biblioteca padrão e fica compilada dentro do executável.

---

## O problema

Um escritório contábil precisa importar as NFS-e de centenas de empresas todo início de mês. O sistema que eles usam hoje resolve as matrizes, mas não baixa as notas das filiais, e também não traz as notas emitidas, porque importa só o que a empresa recebeu. O resto tem que ser feito à mão, empresa por empresa, no portal web que tem captcha.

Este programa cobre essa parte: busca os XMLs direto da API oficial e deixa os arquivos organizados em disco, prontos para importação.

---

## A interface

![Tela de download de NFS-e](docs/tela.png)

Quem opera o programa no dia a dia são auxiliares contábeis, então linha de comando não serve. O comando `--tela` sobe um servidor local e a pessoa trabalha pelo navegador: busca a empresa pelo nome ou CNPJ, clica, e vê quantas notas vieram e em que pasta foram salvas.

A lista é agrupada pela raiz do CNPJ, então um clique baixa a matriz e todas as filiais da mesma empresa. Ela nasce de um CSV de clientes, importado uma única vez, e depois se mantém sozinha: a empresa ligada no gerenciador de certificados entra com o nome do certificado, e as filiais são descobertas na própria API.

Na máquina de quem opera, o programa é um executável único e sem argumento nenhum: duplo clique abre a tela no navegador, sem janela de terminal. Ele procura o `config.json` ao lado do próprio executável e escreve o log num arquivo na mesma pasta, porque sem console não haveria onde ler mensagem alguma. Erro na subida aparece numa caixa do Windows.

---

## Como funciona

O ADN não aceita consulta por data. Ele funciona como uma caixa postal numerada: cada documento destinado a um CNPJ recebe um número sequencial (o NSU), e a única pergunta possível é "o que chegou depois do NSU X?".

```
1. Usa o certificado da empresa instalado no Windows ou, se não houver, abre o .pfx (convertendo o formato se precisar)
2. Autentica no ADN por TLS mútuo, usando o certificado como credencial
3. Pede lotes a partir do último NSU lido      ── repete até acabar
4. Cada documento vem compactado em gzip e codificado em base64
5. Desembrulha e grava o XML em disco
6. Salva o último NSU para a próxima execução continuar de onde parou
```

A primeira execução de uma empresa traz o histórico inteiro. As seguintes trazem só o que chegou desde a última vez. Na prática, uma empresa com anos de notas leva alguns minutos na primeira vez e poucos segundos nos meses seguintes.

---

## Decisões técnicas

**Certificados em BER que o Go não lê.** Os certificados ICP-Brasil mais antigos vêm codificados em BER, e a biblioteca padrão do Go só aceita DER. Tentei escrever um conversor em Go, mas não funcionou: esses arquivos têm várias camadas de BER aninhadas, e o conversor genérico corrompia o resultado. Resolvi chamando o PowerShell para reimportar e reexportar o certificado, já que o Windows regrava em DER. O resultado vai para um cache, então a conversão acontece uma vez só por certificado.

**Usar um certificado sem ter a chave.** Gerenciadores de certificado instalam no Windows só a empresa que a pessoa liga, com a chave marcada como não exportável. O TLS do Go aceita qualquer chave que implemente `crypto.Signer`, então o programa entrega uma que repassa cada assinatura para o Windows (`NCryptSignHash`). A chave nunca passa pelo programa, e nenhuma dependência nova foi necessária. A tela lê só o nome dos certificados instalados (o que não pede senha) para pôr a empresa ligada no topo da lista, e inclui na lista a que ainda não está no cadastro, com o nome do certificado.

**Descobrir as filiais sem cadastro.** O certificado traz só o CNPJ da matriz, e a API não lista os estabelecimentos de uma raiz. Então o programa monta os CNPJs 0001, 0002, 0003... (calculando os dígitos verificadores) e pergunta à API se cada um tem documento, parando depois de 10 números vazios seguidos. Erro de rede ou limite de requisições não conta como "não existe": a busca para e tenta de novo depois. Conferido contra o cadastro antigo, achou todas as filiais com nota e nenhuma a mais.

**Baixar filiais com o certificado da matriz.** O e-CNPJ da matriz vale para a pessoa jurídica inteira. A API tem um parâmetro opcional chamado `cnpjConsulta`, e com ele dá para pedir as notas de uma filial estando autenticado como matriz. Cada estabelecimento tem numeração de NSU própria, então cada um precisa do seu ponteiro.

**O download não pode responder na mesma requisição.** A primeira carga de uma empresa grande leva vários minutos, e o navegador desiste antes disso. Resolvi disparando uma goroutine e respondendo assim que o pedido chega. A página consulta o estado a cada dois segundos até terminar. Esse estado fica num mapa protegido por mutex, e a função de leitura devolve uma cópia, para não entregar o mesmo ponteiro que a goroutine está escrevendo.

**Uma instância só, e o segundo clique volta para ela.** Sem console e sem janela, o programa não tem como ser fechado por quem usa: ele sobe e fica no ar, como um serviço. O efeito disso era que o segundo duplo clique do dia encontrava a porta ocupada e morria numa caixa de erro. Agora, quando o `Listen` falha, o programa abre uma conexão de teste no mesmo endereço: se alguém responde, ele manda o navegador abrir a tela da instância viva e encerra em silêncio. Preferi perguntar por conexão a interpretar o código do erro, porque no Windows volta `WSAEADDRINUSE`, que não casa com `syscall.EADDRINUSE` num `errors.Is` — sobraria comparar texto de mensagem, que quebra sem avisar.

**A letra do drive não é confiável.** Os certificados e o CSV ficam num drive compartilhado, e a letra que ele recebe muda de máquina para máquina, às vezes até na mesma máquina depois de uma reconexão. Como o `config.json` é copiado igual para todas, um caminho fixo quebraria a cada instalação. Se o caminho configurado não existe, o programa refaz o teste trocando a letra por cada uma de C a Z e fica com a primeira que existir. Se nenhuma servir, devolve o caminho original, para a mensagem de erro continuar mostrando o que a pessoa escreveu.

**A pausa entre requisições.** O ADN responde HTTP 429 quando recebe requisições muito seguidas. Na primeira versão deixei dois segundos de pausa entre lotes, por precaução. Depois coloquei um cronômetro em cada busca e vi que ela leva de 0,2 a 0,4 segundo, ou seja, quase todo o tempo de execução era espera. Testei com um segundo e rodaram 13 lotes seguidos sem nenhum 429, o que cortou o tempo pela metade. Não desci mais porque cada 429 custa cinco segundos de backoff, e o ganho ficaria pequeno demais para o risco. A mesma espera crescente vale para queda de rede e para erro 5xx do servidor: são falhas passageiras, e desistir na primeira faria um soluço de dois segundos abortar a empresa inteira.

**Gravar não é o mesmo que chegar.** Numa versão anterior os XMLs eram gravados direto numa pasta sincronizada em nuvem. O programa relatou 12.456 arquivos salvos e nenhuma falha, mas nada tinha chegado ao destino: o sistema operacional aceitava a gravação e o cliente de sincronização falhava depois, sem avisar. Rodei o mesmo código apontando para o disco local e gravou 12.476 de 12.476. Desde então o destino padrão é local.

**Escrita atômica do estado.** O arquivo que guarda os ponteiros é escrito num temporário e depois renomeado por cima do definitivo, então uma interrupção no meio não corrompe o arquivo antigo. O ponteiro também só avança quando o lote inteiro foi gravado sem falha. Preferi que o programa repita documentos a arriscar pular algum, porque arquivo repetido é só sobrescrito.

---

## Requisitos

- Go 1.21 ou superior
- Certificado digital A1, instalado no repositório do Windows do usuário ou em arquivo (`.pfx` ou `.p12`)
- PowerShell 7 (`pwsh`), usado apenas para reconverter certificados em BER. Certificados já em DER, ou já convertidos no cache, não precisam.

---

## Configuração

Copie o arquivo de exemplo:

```bash
cp config.exemplo.json config.json
```

```json
{
  "certificadosDir": "C:\\caminho\\para\\certificados",
  "convertidosDir":  "C:\\caminho\\para\\convertidos",
  "clientesCSV":     "C:\\caminho\\para\\clientes.csv",
  "xmlBaseDir":      "",
  "estadoPath":      "",
  "endereco":       "",
  "atualizacaoExe":  ""
}
```

Os campos deixados vazios assumem valores padrão e criam as pastas sozinhos: `~/Documents/NFSE` para os XMLs, `~/Documents/NFSE/_controle/nsu.json` para o ponteiro e `localhost:8080` para a interface. Isso permite rodar numa máquina nova sem configurar nada.

`atualizacaoExe` é opcional: o caminho de um `portalnacional.exe` numa pasta compartilhada. Preenchido, o programa confere esse arquivo ao abrir e a cada hora e, se for uma versão diferente, se troca por ela e reinicia sozinho. Assim uma atualização chega a todas as máquinas copiando o exe para um lugar só.

O `config.json` não vai para o controle de versão, porque contém caminhos internos. O arquivo `clientes.exemplo.csv` mostra o formato do CSV, lido só na primeira vez; depois a lista vive em `empresas.json`, ao lado do `nsu.json`.

---

## Uso

```bash
go run . --tela                          # interface web em http://localhost:8080
go run . --segundo-plano                 # a mesma tela sem abrir o navegador (usado ao ligar o Windows)
go run . --empresa <raiz8> [cnpj14...]   # uma empresa; sem CNPJ, usa os da lista
go run . --todas [limite]                # todas as empresas da lista
go run . --scan                          # lista os certificados encontrados
go run . --cert <raiz8>                  # mostra o certificado de uma raiz
go run . --resetar <raiz8|cnpj14>        # apaga o ponteiro e força rebaixar tudo
go run . <arquivo.pfx> <senha> [cnpj14]  # modo direto, sem CSV
```

O executável que vai para as máquinas dos auxiliares é gerado com:

```bash
go build -ldflags="-H=windowsgui" -o portalnacional.exe .
```

A flag remove a saída padrão, então esse binário serve só para a tela: os modos de linha de comando acima não teriam onde imprimir e precisam do `go run`, que compila sem ela.

O `--resetar` existe porque o programa decide o que baixar olhando só o ponteiro, nunca o disco. Se alguém apagar os XMLs sem apagar o ponteiro, o programa entende que já entregou aquelas notas e não busca de novo.

---

## Saída em disco

```
NFSE/
└── RAZAO SOCIAL_00000000/          ← raiz do CNPJ, agrupa matriz e filiais
    └── 00000000000100/             ← estabelecimento
        ├── 2026-07/                ← mês de emissão
        │   ├── tomadas/
        │   │   └── <chave-de-acesso>.xml
        │   └── prestadas/
        │       └── <chave-de-acesso>.xml
        └── _eventos/
            └── <chave-de-acesso>-<nsu>.xml
```

O mês vem da data de emissão da NFS-e lida do próprio XML (`dhProc`), e não da competência (`dCompet`), porque é pela emissão que o escritório confere as notas: uma nota emitida em novembro com competência de outubro fica em novembro. Notas baixadas quando a pasta seguia a competência são movidas para o mês certo no download seguinte daquele CNPJ, sem baixar de novo. Tomadas e prestadas ficam separadas comparando o CNPJ do prestador, que vem dentro da chave de acesso, com o CNPJ consultado. Usei o formato `AAAA-MM` para as pastas ficarem em ordem cronológica no explorador de arquivos. Os eventos, como cancelamentos, levam o NSU no nome porque chegam com a mesma chave de acesso da nota que alteram.

O painel do mês mostra a quantidade e o valor total dos serviços, separados em tomadas e prestadas. Notas canceladas ou substituídas ficam fora do valor.

O botão **Consultar** mostra a conferência descrita abaixo sem baixar: soma às notas já salvas as que a API ainda tem para entregar, lidas só na memória, sem gravar arquivo nem avançar o ponteiro. Se a API ou o certificado falhar, mostra o que está salvo e avisa que está incompleto.

Depois do download, a tela lista as notas com competência em um mês e emissão em outro, mostrando o mês certo (o da emissão) e o mês em que podem ter sido lançadas. O programa só aponta: ele não lê nem altera o sistema contábil. Clicar numa nota abre os dados dela em outra aba, com opção de imprimir e de baixar o XML.

---

## Limitações

- A API não filtra por data, então a filtragem por mês precisa ser feita depois, sobre os XMLs já baixados.
- Notas emitidas e recebidas chegam misturadas. Para separar é preciso comparar o CNPJ do prestador, que está dentro da chave de acesso, com o CNPJ consultado.
- Só um download por vez. O arquivo de ponteiro é único, e duas execuções ao mesmo tempo sobrescreveriam o registro uma da outra.
- Filial que nunca teve nota não é descoberta: para a API, ela responde igual a um CNPJ que não existe. Também não há o que baixar dela.
- A reconversão de certificados BER depende do Windows.
- O programa não se encerra pela tela. Ele sobe e fica no ar, e fechar a aba do navegador não desliga o servidor.

---

## Stack

Go, TLS mútuo (mTLS), PKCS#12, REST, gzip, base64, `net/http`, `html/template`, `//go:embed`.

---

## Licença

MIT
