package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

const announceInterval = 30 * time.Second

// announcement é o contrato com o doctracker: as tags JSON não mudam sem mudar lá também.
type announcement struct {
	User string `json:"usuario"`
	Port int    `json:"porta"`
}

var announceClient = &http.Client{
	Timeout: 5 * time.Second,
	// Seguir um redirecionamento para o login daria 200 sem nada registrado.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// keepAnnouncing conta ao doctracker em que porta está o Portal desta pessoa. O aviso vence lá em 90s.
func keepAnnouncing(doctracker, user string, port int) {
	lastProblem := ""
	for {
		problem := ""
		if err := announce(doctracker, user, port); err != nil {
			problem = err.Error()
		}

		if problem != lastProblem {
			if problem == "" {
				log.Println("Aviso ao doctracker voltou a funcionar")
			} else {
				log.Println("Aviso ao doctracker falhou, continuo tentando:", problem)
			}
			lastProblem = problem
		}
		time.Sleep(announceInterval)
	}
}

func announce(doctracker, user string, port int) error {
	body, err := json.Marshal(announcement{User: user, Port: port})
	if err != nil {
		return err
	}

	url := strings.TrimRight(doctracker, "/") + "/portal-nacional/aviso"
	response, err := announceClient.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		// O erro do Go traz a porta de saída, que muda a cada tentativa e repetiria a linha no log.
		return fmt.Errorf("sem resposta de %s", url)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("%s respondeu %d", url, response.StatusCode)
	}
	return nil
}
