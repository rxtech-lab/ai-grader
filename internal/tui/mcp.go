package tui

import (
	"fmt"
	"strconv"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/gradebookmcp"
)

func (m *model) mcpView() (title, body, help string) {
	settings, url := m.mcp.Settings(), m.mcp.URL()
	status, toggle := "Disabled", "Enter enable"
	if url != "" {
		status, toggle = "Running", "Enter disable"
	} else if settings.Enabled {
		status, toggle = "Stopped", "Enter disable"
	}
	body = fmt.Sprintf("Server  %s\nPort    %d", status, settings.Port)
	help = toggle + "   P edit port"
	if url != "" {
		body += "\nURL     " + url
		help += "   C copy URL"
	}
	if err := m.mcp.StartupError(); err != nil {
		body += "\n\n" + m.wrap(err.Error())
	}
	return "MCP Settings", body + "\n\nAvailable to MCP clients on this computer while Grader runs.", help + "   Esc back"
}

func (m *model) mcpKey(key string) tea.Cmd {
	settings := m.mcp.Settings()
	switch key {
	case "enter", " ":
		settings.Enabled = !settings.Enabled
		return m.applyMCP(settings)
	case "p", "P":
		return m.form(mcpPort, strconv.Itoa(settings.Port), strconv.Itoa(gradebookmcp.DefaultPort))
	case "c", "C":
		if url := m.mcp.URL(); url != "" {
			m.message, m.messageKind = "MCP URL copied.", noticeMessage
			if err := clipboard.WriteAll(url); err != nil {
				m.message, m.messageKind = err.Error(), errorMessage
			}
		}
	}
	return nil
}

func (m *model) saveMCPPort(value string) tea.Cmd {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		m.message, m.messageKind = "Enter a port from 1 to 65535.", errorMessage
		return nil
	}
	settings := m.mcp.Settings()
	settings.Port = port
	return m.applyMCP(settings)
}

func (m *model) applyMCP(settings gradebookmcp.Settings) tea.Cmd {
	if err := m.mcp.Apply(settings); err != nil {
		m.message, m.messageKind = err.Error(), errorMessage
		return nil
	}
	wasPort := m.page == mcpPort
	m.show(mcpSettings)
	m.messageKind = noticeMessage
	switch {
	case wasPort:
		m.message = "MCP port saved."
	case settings.Enabled:
		m.message = "MCP server enabled."
	default:
		m.message = "MCP server disabled."
	}
	return nil
}
