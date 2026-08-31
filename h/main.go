package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	cwdFile := flag.String("cwd-file", "", "Path to file where last directory should be written")
	flag.Parse()

	// Environment variable fallback
	if *cwdFile == "" {
		*cwdFile = os.Getenv("H_CWD_FILE")
	}

	startDir := ""
	if flag.NArg() > 0 {
		startDir = flag.Arg(0)
	}

	model := InitialModel(startDir, *cwdFile)
	p := tea.NewProgram(model, tea.WithAltScreen(), tea.WithMouseCellMotion())

	finalModel, err := p.Run()
	if err != nil {
		fmt.Printf("h 실행 오류: %v\n", err)
		os.Exit(1)
	}

	if fm, ok := finalModel.(Model); ok {
		if fm.Terminal != nil {
			fm.Terminal.Close()
		}
		fm.SaveExitDir()
	}
}
