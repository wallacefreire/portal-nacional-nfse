package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const regroupedMarker = ".por-emissao"

// regroupByIssueMonth move para o mês de emissão as notas guardadas quando a pasta seguia a competência.
// O marcador só é gravado se tudo deu certo; com falha, o próximo download tenta de novo.
func regroupByIssueMonth(cnpjFolder string) error {
	marker := filepath.Join(cnpjFolder, regroupedMarker)
	if _, err := os.Stat(marker); err == nil {
		return nil
	}

	moved := 0
	var failures []error

	for _, monthDir := range subdirs(cnpjFolder) {
		if filepath.Base(monthDir) == "_eventos" {
			continue
		}
		for _, direction := range []string{folderTaken, folderProvided} {
			count, err := regroupDir(cnpjFolder, monthDir, direction)
			moved += count
			if err != nil {
				failures = append(failures, err)
			}
		}
		// os.Remove só apaga pasta vazia.
		os.Remove(monthDir)
	}

	if moved > 0 {
		log.Printf("%d notas movidas para o mês de emissão em %s", moved, cnpjFolder)
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}

	if err := os.MkdirAll(cnpjFolder, 0o755); err != nil {
		return err
	}
	return os.WriteFile(marker, nil, 0o644)
}

func regroupDir(cnpjFolder, monthDir, direction string) (int, error) {
	sourceDir := filepath.Join(monthDir, direction)
	entries, err := os.ReadDir(sourceDir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}

	moved := 0
	var failures []error

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".xml") {
			continue
		}

		source := filepath.Join(sourceDir, entry.Name())
		content, err := os.ReadFile(source)
		if err != nil {
			failures = append(failures, err)
			continue
		}

		month := extractIssueMonth(content)
		if !validCompetence(month) || month == filepath.Base(monthDir) {
			continue
		}

		targetDir := filepath.Join(cnpjFolder, month, direction)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			failures = append(failures, err)
			continue
		}
		if err := os.Rename(source, filepath.Join(targetDir, entry.Name())); err != nil {
			failures = append(failures, err)
			continue
		}
		moved++
	}

	os.Remove(sourceDir)
	return moved, errors.Join(failures...)
}
