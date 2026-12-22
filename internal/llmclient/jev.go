package llmclient

import (
	"encoding/base64"
	"encoding/json"
)

const (
	jevDecidePath        = "/v1/systemone"
	openrouterDecidePath = "/decisions"
)

type jevQuestion struct {
	Type         string             `json:"type"`
	Instructions string             `json:"instructions"`
	Criteria     map[string]*string `json:"criteria,omitempty"`
}

func jevBody(req DecisionRequest) ([]byte, error) {
	qs := make(map[string]jevQuestion, len(req.Questions))
	for i, q := range req.Questions {
		jq := jevQuestion{Type: "noul", Instructions: q.Instructions}
		if q.Type == TypeYesNo && (q.Yes != "" || q.No != "") {
			jq.Criteria = map[string]*string{"true": nonEmpty(q.Yes), "false": nonEmpty(q.No)}
		}
		if q.Type == TypeChoice {
			jq.Type = "choice"
			jq.Criteria = make(map[string]*string, len(q.Options))
			for _, o := range q.Options {
				var d *string
				if o.Description != "" {
					d = &o.Description
				}
				jq.Criteria[o.Name] = d
			}
		}
		qs[questionKey(i)] = jq
	}
	body := map[string]any{"model": req.ModelID, "state": req.Content, "questions": qs}
	if len(req.Images) > 0 {
		assets := make(map[string]any, len(req.Images))
		for _, img := range req.Images {
			assets[img.Ref] = map[string]any{"type": "image", "format": "png", "data_base64": base64.StdEncoding.EncodeToString(img.PNG)}
		}
		body["assets"] = assets
	}
	return encodeNoHTML(body)
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type jevAnswer struct {
	Type          string              `json:"type"`
	Noul          *float64            `json:"noul"`
	Choice        *string             `json:"choice"`
	Confidence    *float64            `json:"confidence"`
	Probabilities map[string]*float64 `json:"probabilities"`
}

func unit(f *float64) bool { return f != nil && *f >= 0 && *f <= 1 }

func jevParse(body []byte, qs []Question) (decoded, string) {
	var d decoded
	if !json.Valid(body) {
		return d, ReasonNotJSON
	}
	var doc struct {
		Model   string                     `json:"model"`
		Answers map[string]json.RawMessage `json:"answers"`
		Usage   struct {
			In  *int64 `json:"input_tokens"`
			Out *int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return d, ReasonWrongShape
	}
	d.model, d.in, d.out = doc.Model, doc.Usage.In, doc.Usage.Out
	if doc.Answers == nil {
		return d, ReasonWrongShape
	}
	out := make(map[string]Answer, len(qs))
	for i, q := range qs {
		raw, ok := doc.Answers[questionKey(i)]
		var a jevAnswer
		if !ok || json.Unmarshal(raw, &a) != nil {
			return d, ReasonBadAnswers
		}
		if q.Type == TypeYesNo {
			if a.Type != "noul" || !unit(a.Noul) {
				return d, ReasonBadAnswers
			}
			p := *a.Noul
			out[q.ID] = Answer{Yes: p >= 0.5, Probability: &p}
			continue
		}
		if a.Type != "choice" || a.Choice == nil || !unit(a.Confidence) || a.Probabilities == nil {
			return d, ReasonBadAnswers
		}
		names := make(map[string]bool, len(q.Options))
		for _, o := range q.Options {
			names[o.Name] = true
		}
		if !names[*a.Choice] {
			return d, ReasonBadAnswers
		}
		probs := make(map[string]float64, len(a.Probabilities))
		for k, v := range a.Probabilities {
			if !names[k] || !unit(v) {
				return d, ReasonBadAnswers
			}
			probs[k] = *v
		}
		conf := *a.Confidence
		out[q.ID] = Answer{Choice: *a.Choice, Confidence: &conf, Probabilities: probs}
	}
	d.answers = out
	return d, ""
}
