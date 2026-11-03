package tui

import (
	"strings"
	"testing"
)

func TestHelpStartsWithThisScreenAndScrolls(t *testing.T) {
	m := shellModel()
	m.h = 20
	m.openSection(secProjects)
	m = press(t, m, "?")
	if !m.showHelp {
		t.Fatal("? did not open help")
	}
	body := m.helpBody()
	if !strings.Contains(body, "On this screen: Projects") || !strings.Contains(body, "more, j to scroll") {
		t.Fatalf("help body:\n%s", body)
	}
	m = press(t, m, "j", "j")
	if !m.showHelp || m.helpOff != 2 {
		t.Fatalf("j should scroll help: open %v off %d", m.showHelp, m.helpOff)
	}
	m = press(t, m, "x")
	if m.showHelp || m.helpOff != 0 {
		t.Fatal("another key should close help and reset its scroll")
	}
	m.openSection(secDeploys)
	if !strings.Contains(m.helpLines()[2], "Deploys") {
		t.Errorf("on Deploys, help starts with %q", m.helpLines()[2])
	}
}

func TestStatusLineKeepsHelpHint(t *testing.T) {
	m := shellModel()
	m.w = 50
	line := m.statusLine("enter open · f find in folder · a add · d remove · ctrl+p commands")
	if !strings.Contains(line, "? help") {
		t.Errorf("narrow status line dropped ? help: %q", line)
	}
}
