package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// RemoteNotes são as notas que o ADN tem e o disco ainda não. Vivem só na memória:
// a consulta não grava XML nem avança o ponteiro. Depois de publicada na Task, ninguém altera.
type RemoteNotes struct {
	notes     map[remoteKey]remoteNote
	cancelled map[string]bool
}

type remoteKey struct {
	cnpj string
	key  string
}

type remoteNote struct {
	month     string
	direction string
	cents     int64
	centsErr  error
	content  []byte // só nas notas com competência em outro mês, as únicas que a tela lista
}

var errNothingSaved = errors.New("nenhuma nota salva")

func startConsult(config Config, catalog *Catalog, company *Company) (*Task, error) {
	task, err := reserveTask(company)
	if err != nil {
		return nil, err
	}
	clone := *task
	go func() {
		company := catalog.refreshBranches(config, company)
		runConsult(config, company, task)
	}()
	return &clone, nil
}

func runConsult(config Config, company *Company, task *Task) {
	folder, err := savedFolder(config.XMLBaseDir, company)
	if err != nil && !errors.Is(err, errNothingSaved) {
		finish(task, "erro", 0, 0, "", err.Error())
		return
	}

	state, err := loadState(config.StatePath)
	if err != nil {
		finish(task, "erro", 0, 0, "", err.Error())
		return
	}

	httpClient, certificate, err := clientForRoot(config, company.Root)
	switch {
	case err != nil:
		finishIncomplete(task, folder, issueKind(err), err)
		return
	case time.Now().After(certificate.NotAfter):
		finishIncomplete(task, folder, IssueExpired, errors.New("vencido em "+certificate.NotAfter.Format("02/01/2006")))
		return
	}

	if folder == "" {
		name := strings.TrimSpace(strings.Split(certificate.Subject.CommonName, ":")[0])
		folder = companyFolder(config, name, company.Root)
	}

	remote := &RemoteNotes{notes: map[remoteKey]remoteNote{}, cancelled: map[string]bool{}}
	var failures []error
	for i, cnpj := range company.CNPJs {
		if i > 0 {
			time.Sleep(pauseBetweenBatches)
		}
		task.startStep(i+1, len(company.CNPJs))

		cnpjFolder := filepath.Join(folder, cnpj)
		startNSU := state[cnpj]
		if _, err := os.Stat(cnpjFolder); errors.Is(err, os.ErrNotExist) {
			// Sem pasta não há nota salva: o ponteiro esconderia o que veio antes dele.
			startNSU = 0
		}
		if err := remote.fetch(httpClient, startNSU, cnpjFolder, cnpj, task); err != nil {
			log.Printf("consulta do CNPJ %s: %v", cnpj, err)
			failures = append(failures, err)
		}
	}

	tasksMutex.Lock()
	task.Remote = remote
	if len(failures) > 0 {
		task.Warning = "Incompleto: " + IssueQueryFailed
	}
	tasksMutex.Unlock()
	finish(task, "pronto", 0, 0, folder, "")
}

// finishIncomplete mostra o que está salvo com aviso; sem nada salvo, só a pendência.
func finishIncomplete(task *Task, folder, kind string, reason error) {
	log.Printf("consulta da raiz %s: %v", task.Root, reason)
	if folder == "" {
		task.setIssue(kind)
		finish(task, "pendente", 0, 0, "", reason.Error())
		return
	}
	tasksMutex.Lock()
	task.Warning = "Incompleto: " + kind
	tasksMutex.Unlock()
	finish(task, "pronto", 0, 0, folder, "")
}

func (remote *RemoteNotes) fetch(httpClient *http.Client, nsu int64, cnpjFolder, cnpj string, task *Task) error {
	unreadable := 0
	for {
		distribution, err := fetchBatchWithRetry(httpClient, nsu, cnpj)
		if err != nil {
			return err
		}
		if distribution.StatusProcessamento == "NENHUM_DOCUMENTO_LOCALIZADO" || len(distribution.LoteDFe) == 0 {
			break
		}

		highestNSU := nsu
		for _, document := range distribution.LoteDFe {
			highestNSU = max(highestNSU, document.NSU)

			content, err := unwrapXML(document.ArquivoXml)
			if err != nil {
				unreadable++
				continue
			}
			remote.add(document, content, cnpjFolder, cnpj)
		}
		task.progress(len(distribution.LoteDFe), 0)

		if highestNSU <= nsu {
			break
		}
		nsu = highestNSU
		time.Sleep(pauseBetweenBatches)
	}

	if unreadable > 0 {
		return fmt.Errorf("%d documentos ilegíveis", unreadable)
	}
	return nil
}

func (remote *RemoteNotes) add(document FiscalDocument, content []byte, cnpjFolder, cnpj string) {
	if document.TipoDocumento == "EVENTO" {
		if isCancelEvent(content) {
			remote.cancelled[document.ChaveAcesso] = true
		}
		return
	}

	note := remoteNote{
		month:     extractIssueMonth(content),
		direction: serviceDirection(document.ChaveAcesso, cnpj),
	}
	saved := filepath.Join(cnpjFolder, note.month, note.direction, document.ChaveAcesso+".xml")
	if _, err := os.Stat(saved); err == nil {
		return
	}
	note.cents, note.centsErr = noteCents(content)
	if monthFromTag(content, "<dCompet>") != note.month {
		note.content = content
	}
	remote.notes[remoteKey{cnpj, document.ChaveAcesso}] = note
}

// addCounts soma as notas da memória às contadas no disco.
func (remote *RemoteNotes) addCounts(summary []MonthFolder, month string) {
	if remote == nil {
		return
	}
	for id, note := range remote.notes {
		if note.month != month {
			continue
		}
		i := slices.IndexFunc(summary, func(folder MonthFolder) bool { return folder.CNPJ == id.cnpj })
		if i < 0 {
			continue
		}
		if note.direction == folderProvided {
			summary[i].Provided++
		} else {
			summary[i].Taken++
		}
	}
}

func (remote *RemoteNotes) toReview(month string) ([]ReviewNote, error) {
	if remote == nil {
		return nil, nil
	}
	var notes []ReviewNote
	for id, note := range remote.notes {
		if note.content == nil {
			continue
		}
		found, err := reviewNote(note.content, id.key, id.cnpj, note.direction, month)
		if err != nil {
			return nil, err
		}
		if found != nil {
			notes = append(notes, *found)
		}
	}
	return notes, nil
}

func (remote *RemoteNotes) content(cnpj, key string) []byte {
	if remote == nil {
		return nil
	}
	return remote.notes[remoteKey{cnpj, key}].content
}

func (remote *RemoteNotes) isCancelled(key string) bool {
	return remote != nil && remote.cancelled[key]
}
