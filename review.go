package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ReviewNote é uma nota com competência e emissão em meses diferentes: pode ter sido lançada no mês errado.
type ReviewNote struct {
	CNPJ            string `json:"cnpj"`
	Key             string `json:"chave"`
	Number          string `json:"numero"`
	Direction       string `json:"tipo"`
	Partner         string `json:"parceiro"`
	Value           string `json:"valor"`
	IssueDate       string `json:"emissao"`
	CompetenceDate  string `json:"competencia"`
	IssueMonth      string `json:"mesEmissao"`
	CompetenceMonth string `json:"mesCompetencia"`
}

func sortByIssueDate(notes []ReviewNote) {
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].IssueDate < notes[j].IssueDate })
}

type noteXML struct {
	Number    string `xml:"infNFSe>nNFSe"`
	IssueDate string `xml:"infNFSe>dhProc"`
	Issuer    string `xml:"infNFSe>emit>xNome"`
	Taker     string `xml:"infNFSe>DPS>infDPS>toma>xNome"`
	Date      string `xml:"infNFSe>DPS>infDPS>dCompet"`
	Value     string `xml:"infNFSe>DPS>infDPS>valores>vServPrest>vServ"`
}

// notesToReview devolve as notas que entram ou saem do mês conforme se olhe a emissão ou a competência.
func notesToReview(companyDir string, cnpjs []string, month string) ([]ReviewNote, error) {
	notes := []ReviewNote{}

	for _, cnpj := range cnpjs {
		cnpjFolder := filepath.Join(companyDir, cnpj)
		if _, err := os.Stat(cnpjFolder); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if _, err := os.Stat(filepath.Join(cnpjFolder, regroupedMarker)); err != nil {
			return nil, fmt.Errorf("as notas de %s ainda não foram organizadas por emissão: %w", cnpj, err)
		}

		for _, monthDir := range subdirs(cnpjFolder) {
			// Nota com competência no mês e emissão depois mora numa pasta posterior; as anteriores não interessam.
			folderMonth := filepath.Base(monthDir)
			if !validCompetence(folderMonth) || folderMonth < month {
				continue
			}
			for _, direction := range []string{folderTaken, folderProvided} {
				found, err := reviewDir(filepath.Join(monthDir, direction), cnpj, direction, month)
				if err != nil {
					return nil, err
				}
				notes = append(notes, found...)
			}
		}
	}

	sortByIssueDate(notes)
	return notes, nil
}

// reviewNote devolve nil quando a nota não tem o que conferir no mês.
func reviewNote(content []byte, key, cnpj, direction, month string) (*ReviewNote, error) {
	issueMonth := extractIssueMonth(content)
	competenceMonth := monthFromTag(content, "<dCompet>")
	if issueMonth == competenceMonth || !validCompetence(issueMonth) || !validCompetence(competenceMonth) {
		return nil, nil
	}
	if issueMonth != month && competenceMonth != month {
		return nil, nil
	}

	var note noteXML
	if err := xml.Unmarshal(content, &note); err != nil {
		return nil, err
	}

	partner := note.Issuer
	if direction == folderProvided {
		partner = note.Taker
	}

	return &ReviewNote{
		CNPJ:            cnpj,
		Key:             key,
		Number:          note.Number,
		Direction:       direction,
		Partner:         partner,
		Value:           note.Value,
		IssueDate:       note.IssueDate,
		CompetenceDate:  note.Date,
		IssueMonth:      issueMonth,
		CompetenceMonth: competenceMonth,
	}, nil
}

func reviewDir(dir, cnpj, direction, month string) ([]ReviewNote, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var notes []ReviewNote
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".xml") {
			continue
		}

		path := filepath.Join(dir, entry.Name())
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}

		key := strings.TrimSuffix(entry.Name(), ".xml")
		note, err := reviewNote(content, key, cnpj, direction, month)
		if err != nil {
			return nil, fmt.Errorf("lendo %s: %w", path, err)
		}
		if note != nil {
			notes = append(notes, *note)
		}
	}
	return notes, nil
}
