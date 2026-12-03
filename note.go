package main

import (
	"bytes"
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed note.html
var noteHTML string

var notePage = template.Must(template.New("note").Funcs(template.FuncMap{
	"dinheiro": formatMoney,
	"data":     formatDate,
}).Parse(noteHTML))

// noteDetail é o que a página da nota mostra; tudo vem do XML salvo ou do que a consulta leu na memória.
type noteDetail struct {
	Number         string    `xml:"infNFSe>nNFSe"`
	IssueDate      string    `xml:"infNFSe>dhProc"`
	City           string    `xml:"infNFSe>xLocPrestacao"`
	ServiceName    string    `xml:"infNFSe>xTribNac"`
	Issuer         noteParty `xml:"infNFSe>emit"`
	Taker          noteParty `xml:"infNFSe>DPS>infDPS>toma"`
	CompetenceDate string    `xml:"infNFSe>DPS>infDPS>dCompet"`
	ServiceCode    string    `xml:"infNFSe>DPS>infDPS>serv>cServ>cTribNac"`
	Description    string    `xml:"infNFSe>DPS>infDPS>serv>cServ>xDescServ"`
	ExtraInfo      string    `xml:"infNFSe>DPS>infDPS>serv>infoCompl>xInfComp"`
	Value          string    `xml:"infNFSe>DPS>infDPS>valores>vServPrest>vServ"`
	ISSWithheld    string    `xml:"infNFSe>DPS>infDPS>valores>trib>tribMun>tpRetISSQN"`
	WithheldINSS   string    `xml:"infNFSe>DPS>infDPS>valores>trib>tribFed>vRetCP"`
	WithheldIRRF   string    `xml:"infNFSe>DPS>infDPS>valores>trib>tribFed>vRetIRRF"`
	WithheldCSLL   string    `xml:"infNFSe>DPS>infDPS>valores>trib>tribFed>vRetCSLL"`
	TaxBase        string    `xml:"infNFSe>valores>vBC"`
	Rate           string    `xml:"infNFSe>valores>pAliqAplic"`
	ISS            string    `xml:"infNFSe>valores>vISSQN"`
	TotalWithheld  string    `xml:"infNFSe>valores>vTotalRet"`
	NetValue       string    `xml:"infNFSe>valores>vLiq"`

	Key       string
	Cancelled bool
	XMLLink   string
}

type noteParty struct {
	Name string `xml:"xNome"`
	CNPJ string `xml:"CNPJ"`
	CPF  string `xml:"CPF"`
}

// cancelEvents são os eventos que tiram a nota de circulação: cancelamento, substituição, deferido e de ofício.
var cancelEvents = []string{"<e101101", "<e105102", "<e105104", "<e305101"}

func serveNote(w http.ResponseWriter, r *http.Request, companies map[string]*Company) {
	company, companyDir, month, ok := monthRequest(w, r, companies)
	if !ok {
		return
	}

	query := r.URL.Query()
	cnpj, direction, key := query.Get("cnpj"), query.Get("tipo"), query.Get("chave")
	if !slices.Contains(company.CNPJs, cnpj) ||
		(direction != folderTaken && direction != folderProvided) || !validKey(key) {
		http.Error(w, "Nota inválida", http.StatusBadRequest)
		return
	}

	cnpjFolder := filepath.Join(companyDir, cnpj)
	remote := remoteNotes(company.Root)
	content, err := os.ReadFile(filepath.Join(cnpjFolder, month, direction, key+".xml"))
	if errors.Is(err, os.ErrNotExist) && remote.content(cnpj, key) != nil {
		content, err = remote.content(cnpj, key), nil
	}
	if err != nil {
		log.Println("erro ao abrir a nota:", err)
		http.Error(w, "Nota não encontrada", http.StatusNotFound)
		return
	}

	if query.Get("baixar") == "xml" {
		w.Header().Set("Content-Type", "application/xml")
		w.Header().Set("Content-Disposition", `attachment; filename="`+key+`.xml"`)
		w.Write(content)
		return
	}

	var note noteDetail
	if err := xml.Unmarshal(content, &note); err != nil {
		log.Println("erro ao ler a nota:", err)
		http.Error(w, "Não consegui ler a nota", http.StatusInternalServerError)
		return
	}

	note.Key = key
	note.Cancelled, err = noteCancelled(cnpjFolder, key)
	if err != nil {
		log.Println("erro ao ler os eventos da nota:", err)
		http.Error(w, "Não consegui ler os eventos da nota", http.StatusInternalServerError)
		return
	}
	note.Cancelled = note.Cancelled || remote.isCancelled(key)
	query.Set("baixar", "xml")
	note.XMLLink = "/nota?" + query.Encode()

	var body bytes.Buffer
	if err := notePage.Execute(&body, note); err != nil {
		log.Println("erro ao montar a nota:", err)
		http.Error(w, "Não consegui montar a nota", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(body.Bytes())
}

func noteCancelled(cnpjFolder, key string) (bool, error) {
	events, err := filepath.Glob(filepath.Join(cnpjFolder, "_eventos", key+"-*.xml"))
	if err != nil {
		return false, err
	}
	return anyCancelEvent(events)
}

func anyCancelEvent(paths []string) (bool, error) {
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			return false, err
		}
		if isCancelEvent(content) {
			return true, nil
		}
	}
	return false, nil
}

func isCancelEvent(content []byte) bool {
	return slices.ContainsFunc(cancelEvents, func(event string) bool {
		return bytes.Contains(content, []byte(event))
	})
}

// validKey só aceita os 50 dígitos da chave: ela vira nome de arquivo.
func validKey(key string) bool {
	return len(key) == 50 && onlyDigits(key) == key
}

func (party noteParty) Document() string {
	if d := party.CNPJ; len(d) == 14 {
		return fmt.Sprintf("%s.%s.%s/%s-%s", d[:2], d[2:5], d[5:8], d[8:12], d[12:])
	}
	if d := party.CPF; len(d) == 11 {
		return fmt.Sprintf("%s.%s.%s-%s", d[:3], d[3:6], d[6:9], d[9:])
	}
	return party.CNPJ + party.CPF
}

// formatMoney troca "1234.50" por "R$ 1.234,50" mexendo só no texto, sem passar por float.
func formatMoney(value string) string {
	if value == "" {
		return "-"
	}
	whole, cents, _ := strings.Cut(value, ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "." + whole[i:]
	}
	return "R$ " + whole + "," + (cents + "00")[:max(2, len(cents))]
}

func formatDate(value string) string {
	if len(value) < 10 {
		return value
	}
	return value[8:10] + "/" + value[5:7] + "/" + value[:4]
}
