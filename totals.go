package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// MonthTotal soma o valor do serviço (vServ) em centavos, para não arredondar, sem as notas canceladas.
type MonthTotal struct {
	Cents     int64 `json:"centavos"`
	Cancelled int   `json:"canceladas"`
	Unread    int   `json:"semValor"` // com alguma aqui a soma está incompleta, e a tela não mostra valor
}

func (total *MonthTotal) add(cents int64, err error, cancelled bool) {
	switch {
	case cancelled:
		total.Cancelled++
	case err != nil:
		total.Unread++
	default:
		total.Cents += cents
	}
}

// addTotals soma as notas do disco e as que a consulta leu só na memória.
func addTotals(summary []MonthFolder, month string, remote *RemoteNotes) {
	for i := range summary {
		folder := &summary[i]
		cnpjFolder := filepath.Dir(folder.Path)

		events, err := eventsByKey(cnpjFolder)
		if err != nil {
			log.Println("erro ao ler os eventos para o total do mês:", err)
			folder.TakenTotal.Unread++
			folder.ProvidedTotal.Unread++
			continue
		}

		sumDir(&folder.TakenTotal, filepath.Join(folder.Path, folderTaken), events, remote)
		sumDir(&folder.ProvidedTotal, filepath.Join(folder.Path, folderProvided), events, remote)

		if remote == nil {
			continue
		}
		for id, note := range remote.notes {
			if id.cnpj != folder.CNPJ || note.month != month {
				continue
			}
			total := &folder.TakenTotal
			if note.direction == folderProvided {
				total = &folder.ProvidedTotal
			}
			total.add(note.cents, note.centsErr, remote.isCancelled(id.key))
		}
	}
}

func sumDir(total *MonthTotal, dir string, events map[string][]string, remote *RemoteNotes) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		log.Println("erro ao somar as notas do mês:", err)
		total.Unread++
		return
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".xml") {
			continue
		}

		key := strings.TrimSuffix(entry.Name(), ".xml")
		cancelled, err := anyCancelEvent(events[key])
		cancelled = cancelled || remote.isCancelled(key)

		var cents int64
		if err == nil && !cancelled {
			var content []byte
			if content, err = os.ReadFile(filepath.Join(dir, entry.Name())); err == nil {
				cents, err = noteCents(content)
			}
		}
		if err != nil && !cancelled {
			log.Printf("nota %s fora do total do mês: %v", key, err)
		}
		total.add(cents, err, cancelled)
	}
}

// eventsByKey lista a pasta de eventos uma vez só: procurar nota por nota releria a pasta inteira a cada uma.
func eventsByKey(cnpjFolder string) (map[string][]string, error) {
	dir := filepath.Join(cnpjFolder, "_eventos")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	events := map[string][]string{}
	for _, entry := range entries {
		if key, _, ok := strings.Cut(entry.Name(), "-"); ok && strings.HasSuffix(entry.Name(), ".xml") {
			events[key] = append(events[key], filepath.Join(dir, entry.Name()))
		}
	}
	return events, nil
}

func noteCents(content []byte) (int64, error) {
	var note noteXML
	if err := xml.Unmarshal(content, &note); err != nil {
		return 0, err
	}
	return parseCents(note.Value)
}

// parseCents lê "1234.5" como 123450.
func parseCents(value string) (int64, error) {
	whole, decimals, _ := strings.Cut(strings.TrimSpace(value), ".")
	if whole == "" || len(decimals) > 2 || onlyDigits(whole+decimals) != whole+decimals {
		return 0, fmt.Errorf("valor do serviço inválido: %q", value)
	}
	return strconv.ParseInt(whole+(decimals + "00")[:2], 10, 64)
}
