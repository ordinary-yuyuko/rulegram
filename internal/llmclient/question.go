package llmclient

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	TypeYesNo  = "yes_no"
	TypeChoice = "choice"
	MaxOptions = 255
)

var ErrQuestionsInvalid = errors.New("upstream: invalid questions")

type Question struct {
	ID           string
	Type         string
	Instructions string
	Yes          string
	No           string
	Options      []Option
}

type Option struct {
	Name        string
	Description string
}

type Answer struct {
	Uncertain     bool
	Yes           bool
	Choice        string
	Probability   *float64
	Probabilities map[string]float64
	Confidence    *float64
}

func (a Answer) Word() string {
	switch {
	case a.Uncertain:
		return "uncertain"
	case a.Choice != "":
		return a.Choice
	case a.Yes:
		return "yes"
	default:
		return "no"
	}
}

func ValidateQuestions(qs []Question) error {
	if len(qs) == 0 {
		return ErrQuestionsInvalid
	}
	ids := make(map[string]struct{}, len(qs))
	for _, q := range qs {
		if q.ID == "" || q.Instructions == "" {
			return ErrQuestionsInvalid
		}
		if _, dup := ids[q.ID]; dup {
			return ErrQuestionsInvalid
		}
		ids[q.ID] = struct{}{}
		switch q.Type {
		case TypeYesNo:
			if len(q.Options) != 0 {
				return ErrQuestionsInvalid
			}
		case TypeChoice:
			if len(q.Options) < 1 || len(q.Options) > MaxOptions {
				return ErrQuestionsInvalid
			}
			names := make(map[string]struct{}, len(q.Options))
			for _, o := range q.Options {
				if o.Name == "" {
					return ErrQuestionsInvalid
				}
				if _, dup := names[o.Name]; dup {
					return ErrQuestionsInvalid
				}
				names[o.Name] = struct{}{}
			}
		default:
			return ErrQuestionsInvalid
		}
	}
	return nil
}

func ValidModelID(s string) bool {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) {
		return false
	}
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 200 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
