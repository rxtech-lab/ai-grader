package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// preferences remembers UI choices in the launch directory, including the
// submissions folder last used for each homework.
type preferences struct {
	path string
	mu   sync.Mutex
	data struct {
		Team          gradingTeam       `json:"gradingTeam"`
		LastReviewers *gradingTeam      `json:"lastGradingReviewers,omitempty"`
		GradingAgent  string            `json:"gradingAgent,omitempty"`
		Model         string            `json:"model,omitempty"`
		Concurrency   int               `json:"concurrency,omitempty"`
		Sources       map[string]string `json:"sources,omitempty"` // Gradebook ID to submissions path.
		References    map[string]string `json:"references,omitempty"`
	}
}

func loadPreferences(workspace string) *preferences {
	p := &preferences{path: filepath.Join(workspace, ".grader-web.json")}
	if data, err := os.ReadFile(p.path); err == nil {
		json.Unmarshal(data, &p.data)
	}
	return p
}

func (p *preferences) save() {
	data, err := json.MarshalIndent(p.data, "", "  ")
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(p.path), ".grader-web-*")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return
	}
	if tmp.Close() == nil {
		os.Rename(tmp.Name(), p.path)
	}
}

func (p *preferences) GradingAgent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.data.GradingAgent == "" {
		return "codex"
	}
	return p.data.GradingAgent
}

func (p *preferences) Model() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.Model
}

func (p *preferences) Concurrency() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.data.Concurrency <= 0 {
		return 3
	}
	return p.data.Concurrency
}

func (p *preferences) SetGrading(gradingAgent, model string, concurrency int, team gradingTeam) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if gradingAgent == "" {
		gradingAgent = "codex"
	}
	p.data.Team = team
	p.data.GradingAgent, p.data.Model, p.data.Concurrency = gradingAgent, model, concurrency
	p.save()
}

func (p *preferences) LastReviewers() *gradingTeam {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.LastReviewers
}

func (p *preferences) SetLastReviewers(team gradingTeam) {
	p.mu.Lock()
	defer p.mu.Unlock()
	team.Instructions = ""
	p.data.LastReviewers = &team
	p.save()
}

func (p *preferences) Source(key string) (string, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.Sources[key], p.data.References[key]
}

func (p *preferences) SetSource(key, source, reference string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.data.Sources == nil {
		p.data.Sources = map[string]string{}
	}
	if p.data.References == nil {
		p.data.References = map[string]string{}
	}
	p.data.Sources[key] = source
	if reference == "" {
		delete(p.data.References, key)
	} else {
		p.data.References[key] = reference
	}
	p.save()
}
