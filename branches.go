package main

import (
	"fmt"
	"log"
	"slices"
	"strconv"
	"time"
)

// O certificado traz só o CNPJ dele, e o ADN não lista as filiais de uma raiz. Então o
// programa monta os CNPJs 0001, 0002, 0003... e pergunta ao ADN, com o certificado da
// matriz, se cada um tem documento. Testado em 12/2026 contra o CSV: achou todas as
// filiais com nota, inclusive depois de um número pulado, e nenhuma a mais. CNPJ que não
// existe e filial sem nota respondem igual (NENHUM_DOCUMENTO_LOCALIZADO), por isso filial
// sem nota não entra, e também não faz falta: não há o que baixar dela.
const (
	// branchesCheckInterval: refaz a busca uma vez por dia, para achar filial nova ou
	// que acabou de receber a primeira nota.
	branchesCheckInterval = 24 * time.Hour
	// branchMissesToStop: números vazios seguidos, depois da maior filial conhecida, para
	// parar. Folga para filial fechada no meio da numeração.
	branchMissesToStop = 10
)

// branchCNPJ monta o CNPJ do estabelecimento de número order, com os dígitos verificadores.
func branchCNPJ(root string, order int) string {
	base := fmt.Sprintf("%s%04d", root, order)
	digit := func(s string, weights []int) byte {
		sum := 0
		for i, weight := range weights {
			sum += int(s[i]-'0') * weight
		}
		if rest := sum % 11; rest >= 2 {
			return byte('0' + 11 - rest)
		}
		return '0'
	}
	first := digit(base, []int{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2})
	base += string(first)
	return base + string(digit(base, []int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}))
}

// discoverBranches pergunta por cada número que ainda não está em known e devolve os que
// têm documento. Para no primeiro erro, devolvendo o que já achou: erro não é "não existe".
func discoverBranches(root string, known []string, hasDocuments func(cnpj string) (bool, error), pause time.Duration) ([]string, error) {
	last := 1
	for _, cnpj := range known {
		if len(cnpj) != 14 {
			continue
		}
		if order, err := strconv.Atoi(cnpj[8:12]); err == nil && order > last {
			last = order
		}
	}

	var found []string
	asked := 0
	misses := 0
	for order := 1; order <= 9999 && (order <= last || misses < branchMissesToStop); order++ {
		cnpj := branchCNPJ(root, order)
		if slices.Contains(known, cnpj) {
			continue
		}

		if asked > 0 {
			time.Sleep(pause)
		}
		asked++
		ok, err := hasDocuments(cnpj)
		if err != nil {
			return found, err
		}

		switch {
		case ok:
			found = append(found, cnpj)
			last = max(last, order)
			misses = 0
		case order > last:
			misses++
		}
	}
	return found, nil
}

// refreshBranches procura as filiais da empresa no ADN se a última busca tem mais de um dia,
// grava o que achar e devolve a empresa atualizada. Sem certificado ou com falha, segue com
// as que já conhece: o download não pode depender disso.
func (c *Catalog) refreshBranches(config Config, company *Company) *Company {
	if c == nil || time.Since(company.BranchesChecked) < branchesCheckInterval {
		return company
	}

	client, _, err := clientForRoot(config, company.Root)
	if err != nil {
		return company // o download vai mostrar a pendência do certificado
	}

	found, err := discoverBranches(company.Root, company.CNPJs, func(cnpj string) (bool, error) {
		distribution, err := fetchBatchWithRetry(client, 0, cnpj)
		if err != nil {
			return false, err
		}
		return len(distribution.LoteDFe) > 0, nil
	}, pauseBetweenBatches)

	checked := time.Now()
	if err != nil {
		log.Printf("raiz %s: busca de filiais interrompida, tento de novo no próximo download: %v", company.Root, err)
		checked = time.Time{}
	}
	if len(found) > 0 {
		log.Printf("raiz %s: %d estabelecimento(s) novo(s) achado(s) no ADN", company.Root, len(found))
	}

	if updated := c.addBranches(company.Root, found, checked); updated != nil {
		return updated
	}
	return company
}
