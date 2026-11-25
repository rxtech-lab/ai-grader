package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/export"
)

const exportPlanningLabel = "Preparing export draft…"

type exportConversation struct {
	editor      textinput.Model
	messages    []agent.ExportMessage
	draft       *export.Plan
	report      export.Report
	saved       []export.Saved
	name        string
	linesBehind int
}

func (m *model) openExportChat() tea.Cmd {
	m.course.chatBack = m.page
	if m.chat.editor.Placeholder == "" {
		m.chat.editor = textinput.New()
		m.chat.editor.Prompt = "› "
		m.chat.editor.Placeholder = "Describe or refine an export"
		m.chat.editor.CharLimit = 4000
	}
	return m.focusExportChat()
}

func (m *model) focusExportChat() tea.Cmd {
	m.show(exportChat)
	m.sizeChatEditor()
	return m.chat.editor.Focus()
}

func (m *model) sizeChatEditor() { m.chat.editor.Width = max(4, m.contentWidth()-4) }

func (m *model) updateExportChat(msg tea.Msg) tea.Cmd {
	if m.busy != "" {
		return nil
	}
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "enter":
			return m.sendExportChat()
		case "ctrl+e":
			if m.chat.draft != nil {
				title := m.chat.name
				if title == "" {
					title = "Custom export"
				}
				m.beginReportExport(m.chat.report, title, exportChat)
			}
			return nil
		case "ctrl+s":
			if m.chat.draft != nil {
				return m.form(exportChatSave, "", "Export name")
			}
			return nil
		case "ctrl+o":
			return m.listSavedExports()
		case "pgup":
			height := m.chatHistoryHeight()
			m.chat.linesBehind = min(max(0, len(m.chatLines())-height), m.chat.linesBehind+height)
			return nil
		case "pgdown":
			m.chat.linesBehind = max(0, m.chat.linesBehind-m.chatHistoryHeight())
			return nil
		}
	}
	var cmd tea.Cmd
	m.chat.editor, cmd = m.chat.editor.Update(msg)
	return cmd
}

func (m *model) sendExportChat() tea.Cmd {
	text := strings.TrimSpace(m.chat.editor.Value())
	if text == "" {
		return nil
	}
	planner, ok := m.provider.(agent.ExportPlanner)
	if !ok {
		m.message = "The selected provider does not support export chat."
		return nil
	}
	db := m.db
	request := agent.ExportRequest{Model: m.modelID, Messages: append(slices.Clone(m.chat.messages), agent.ExportMessage{Role: "user", Text: text})}
	if m.chat.draft != nil {
		request.Draft = *m.chat.draft
	}
	type draftResult struct {
		reply  agent.ExportReply
		report export.Report
	}
	return perform(m, exportPlanningLabel, func(ctx context.Context) (draftResult, error) {
		catalog, err := db.ExportCatalog(ctx)
		if err != nil {
			return draftResult{}, err
		}
		request.Catalog = catalog
		reply, err := planner.PlanExport(ctx, request)
		if err != nil || reply.Plan == nil {
			return draftResult{reply: reply}, err
		}
		report, err := db.BuildExport(ctx, *reply.Plan)
		return draftResult{reply, report}, err
	}, func(m *model, draft draftResult) tea.Cmd {
		m.chat.messages = append(request.Messages, agent.ExportMessage{Role: "assistant", Text: draft.reply.Message})
		m.chat.editor.SetValue("")
		m.chat.linesBehind = 0
		if draft.reply.Plan != nil {
			m.chat.draft, m.chat.report, m.chat.name = draft.reply.Plan, draft.report, ""
		}
		return m.chat.editor.Focus()
	})
}

func (m *model) saveChatExport(name string) tea.Cmd {
	if name == "" {
		m.message = "Enter an export name."
		return nil
	}
	db, plan := m.db, *m.chat.draft
	return perform(m, "Saving virtual export…", func(ctx context.Context) (export.Saved, error) {
		return db.SaveExport(ctx, name, plan)
	}, func(m *model, saved export.Saved) tea.Cmd {
		m.chat.name = saved.Name
		m.message = "Saved virtual export " + saved.Name + "."
		return m.focusExportChat()
	})
}

func (m *model) listSavedExports() tea.Cmd {
	return perform(m, "Loading saved virtual exports…", m.db.SavedExports, func(m *model, saved []export.Saved) tea.Cmd {
		m.chat.saved = saved
		m.show(exportChatSaved)
		return nil
	})
}

func (m *model) loadSavedExport() tea.Cmd {
	if len(m.chat.saved) == 0 {
		return nil
	}
	db, saved := m.db, m.chat.saved[m.cursor]
	return perform(m, "Opening virtual export…", func(ctx context.Context) (export.Report, error) {
		return db.BuildExport(ctx, saved.Plan)
	}, func(m *model, report export.Report) tea.Cmd {
		m.chat.draft, m.chat.report, m.chat.name = &saved.Plan, report, saved.Name
		m.chat.messages = []agent.ExportMessage{{Role: "assistant", Text: "Loaded " + saved.Name + "."}}
		m.chat.linesBehind = 0
		m.chat.editor.SetValue("")
		return m.focusExportChat()
	})
}

func (m *model) chatLines() []string {
	var history strings.Builder
	if len(m.chat.messages) == 0 {
		history.WriteString("Describe the class, term, year, and grades or roster you want to export.")
	}
	for i, message := range m.chat.messages {
		if i != 0 {
			history.WriteString("\n\n")
		}
		if message.Role == "user" {
			history.WriteString("You\n")
		} else {
			history.WriteString("Grader\n")
		}
		history.WriteString(message.Text)
	}
	return strings.Split(ansi.Wrap(clean(history.String()), m.contentWidth(), ""), "\n")
}

func (m *model) chatHistoryHeight() int { return max(1, m.height-12) }

func (m *model) exportChatView() (title, body, help string) {
	lines, height := m.chatLines(), m.chatHistoryHeight()
	end := len(lines) - min(m.chat.linesBehind, max(0, len(lines)-height))
	body = strings.Join(lines[max(0, end-height):end], "\n")
	if m.chat.draft != nil {
		kind := "Grade"
		if m.chat.report.RosterOnly {
			kind = "Roster"
		}
		body += fmt.Sprintf("\n\n%s draft · %d rows · %d normalized assignments", kind, len(m.chat.report.Rows), len(m.chat.draft.Normalize))
	}
	body += "\n\n" + m.chat.editor.View()
	help = "Enter send   Ctrl+O saved   PgUp/PgDn scroll   Esc back"
	if m.chat.draft != nil {
		help += "   Ctrl+E export   Ctrl+S save"
	}
	return "Export chat", body, help
}
