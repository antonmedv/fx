package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/antonmedv/clipboard"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-isatty"

	"github.com/antonmedv/fx/internal/complete"
	"github.com/antonmedv/fx/internal/dungeon"
	"github.com/antonmedv/fx/internal/engine"
	"github.com/antonmedv/fx/internal/format"
	"github.com/antonmedv/fx/internal/fuzzy"
	"github.com/antonmedv/fx/internal/jsonpath"
	. "github.com/antonmedv/fx/internal/jsonx"
	"github.com/antonmedv/fx/internal/pretty"
	"github.com/antonmedv/fx/internal/termwidth"
	"github.com/antonmedv/fx/internal/theme"
	"github.com/antonmedv/fx/internal/utils"
)

var (
	inputFormat  *format.Format // nil: JSON, or raw lines with flagRaw
	flagRaw      bool
	flagSlurp    bool
	flagComp     bool
	flagStrict   bool
	flagNoInline bool
	flagNoTUI    bool
)

var flags = []string{
	"--help",
	"--raw",
	"--slurp",
	"--themes",
	"--version",
	"--strict",
	"--no-inline",
	"--no-tui",
	"--dungeon",
}

func init() {
	for _, f := range format.All {
		flags = append(flags, f.Flag)
	}
	for _, name := range flags {
		complete.Flags = append(complete.Flags, complete.Reply{Display: name, Value: name, Type: "flag"})
	}
}

func main() {
	if _, ok := os.LookupEnv("FX_PPROF"); ok {
		f, err := os.Create("cpu.prof")
		if err != nil {
			panic(err)
		}
		err = pprof.StartCPUProfile(f)
		if err != nil {
			panic(err)
		}
		defer f.Close()
		defer pprof.StopCPUProfile()
		memProf, err := os.Create("mem.prof")
		if err != nil {
			panic(err)
		}
		defer memProf.Close()
		defer pprof.WriteHeapProfile(memProf)
	}

	if complete.Complete() {
		os.Exit(0)
		return
	}

	args, act, err := parseFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
	if _, ok := os.LookupEnv("FX_NO_TUI"); ok {
		flagNoTUI = true
	}
	switch act {
	case actionHelp:
		lipgloss.Println(usage())
		return
	case actionVersion:
		fmt.Println(version)
		return
	case actionThemes:
		theme.ThemeTester()
		return
	case actionExportThemes:
		theme.ExportThemes()
		return
	case actionDungeon:
		if err := dungeon.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
		return
	}

	if flagComp {
		shell := flag.String("comp", "", "")
		flag.Parse()
		switch *shell {
		case "bash":
			fmt.Print(complete.Bash)
		case "zsh":
			fmt.Print(complete.Zsh)
		case "fish":
			fmt.Print(complete.Fish)
		default:
			fmt.Println("unknown shell type")
		}
		return
	}

	fd := os.Stdin.Fd()
	stdinIsTty := isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)

	// Check if stdin is actually piped/redirected input, not just non-TTY
	// Default to false (treat as file/code mode) if we can't stat stdin
	stdinIsInput := false
	if stat, err := os.Stdin.Stat(); err == nil {
		// ModeCharDevice is 0 for regular files and pipes, meaning actual data
		stdinIsInput = (stat.Mode() & os.ModeCharDevice) == 0
	}

	var fileName string
	var src io.Reader
	var file io.Closer // nil for stdin

	switch chooseInput(stdinIsTty, stdinIsInput, args, os.Stat) {
	case inputUsage:
		// $ fx
		lipgloss.Println(usage())
		return
	case inputFile:
		// $ fx file.json arg*
		filePath := args[0]
		f := open(filePath)
		if !flagRaw {
			// --raw wins over the extension, like an explicit format flag.
			inputFormat = format.Choose(inputFormat, filePath)
		}
		src = f
		file = f
		engine.FilePath = filePath
		switch {
		case flagRaw:
			engine.FileFormat = "raw text"
		case inputFormat != nil:
			engine.FileFormat = strings.ToUpper(inputFormat.Name)
		}
		engine.SetInput(f)
		fileName = filepath.Base(filePath)
		args = args[1:]
	case inputStdin:
		// cat file.json | fx arg*
		src = os.Stdin
	}

	parser, err := newParser(src)
	if err != nil {
		fmt.Fprint(os.Stderr, err.Error())
		os.Exit(1)
		return
	}

	if flagNoTUI && len(args) == 0 {
		// Print the input instead of opening the viewer.
		args = []string{"."}
	}

	if len(args) > 0 || flagSlurp {
		var err error

		if !flagRaw && inputFormat == nil && !flagSlurp {
			parser = &nonEmptyParser{Parser: parser}
		}

		if flagSlurp {
			parser, err = engine.Slurp(parser)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}

		out := make(chan *Node)
		errCh := make(chan error)
		cancel := make(chan struct{})

		// Single consumer keeps stdout/stderr order identical to engine order.
		done := make(chan int)
		go func() {
			done <- engine.Start(parser, args, out, errCh, cancel)
		}()

		// Colors are stripped from output that is not a terminal, so there
		// they are not rendered at all.
		var stdout io.Writer = os.Stdout
		colors := lipgloss.Writer.Profile > colorprofile.NoTTY
		if colors {
			stdout = lipgloss.Writer
		}
		printer := pretty.NewPrinter(stdout, colors)

		var exitCode int
		failed := false
	loop:
		for {
			select {
			case node := <-out:
				if node.Kind == String {
					// Only an input string, on the fast path, may be invalid.
					unquoted, err := utils.Unquote(node.Value)
					if err != nil {
						fmt.Fprintln(os.Stderr, InvalidString(node.Value))
						failed = true
						continue
					}
					fmt.Println(unquoted)
				} else if node.Kind == Err {
					// Output of println: its own escape sequences are
					// stripped as well when stdout is not a terminal.
					_, _ = lipgloss.Println(pretty.Print(node, !flagNoInline))
				} else {
					_ = printer.Println(node, !flagNoInline)
				}
			case err := <-errCh:
				fmt.Fprintln(os.Stderr, err)
			case exitCode = <-done:
				break loop
			}
		}

		if exitCode == 0 && failed {
			exitCode = 1
		}
		if exitCode != 0 {
			os.Exit(exitCode)
		}
		return
	}

	queryInput := newInput()
	queryInput.Prompt = ""

	commandInput := newInput()
	commandInput.Prompt = ":"

	searchInput := newInput()
	searchInput.Prompt = "/"

	gotoSymbolInput := newInput()
	gotoSymbolInput.Prompt = "@"

	previewSearchInput := newInput()
	previewSearchInput.Prompt = "/"

	spinnerModel := spinner.New()
	spinnerModel.Spinner = spinner.MiniDot

	collapsed := false
	if _, ok := os.LookupEnv("FX_COLLAPSED"); ok {
		collapsed = true
	}

	showLineNumbers := false
	if _, ok := os.LookupEnv("FX_LINE_NUMBERS"); ok {
		showLineNumbers = true
	}

	showSizes := false
	showSizesValue, ok := os.LookupEnv("FX_SHOW_SIZE")
	if ok {
		showSizesValue := strings.ToLower(showSizesValue)
		showSizes = showSizesValue == "true" || showSizesValue == "yes" || showSizesValue == "on" || showSizesValue == "1"
	}

	m := &model{
		suspending:          false,
		showCursor:          true,
		wrap:                true,
		collapsed:           collapsed,
		showSizes:           showSizes,
		showLineNumbers:     showLineNumbers,
		fileName:            fileName,
		queryInput:          queryInput,
		gotoSymbolInput:     gotoSymbolInput,
		commandInput:        commandInput,
		searchInput:         searchInput,
		viewState:           viewState{search: newSearch()},
		previewSearchInput:  previewSearchInput,
		previewSearchCursor: -1,
		spinner:             spinnerModel,
	}

	if err := m.loadHistory(os.Getenv("FX_HISTORY_FILE")); err != nil {
		m.errorf("Cannot load history: %v", err)
	}

	if _, ok := os.LookupEnv("FX_NO_MOUSE"); ok {
		m.noMouse = true
	}
	_, sshConn := os.LookupEnv("SSH_CONNECTION")
	_, sshTTY := os.LookupEnv("SSH_TTY")
	m.sshSession = sshConn || sshTTY

	p := tea.NewProgram(m,
		tea.WithOutput(os.Stderr),
		tea.WithColorProfile(theme.Profile),
	)

	m.rawModeOnEOF = !stdinIsTty
	m.loader = newLoader(0, file, func() (engine.Parser, error) { return parser, nil })

	_, err = p.Run()
	if err != nil {
		panic(err)
	}

	if m.printErrorOnExit != nil {
		fmt.Println(m.printErrorOnExit.Error())
	} else if m.printOnExit {
		fmt.Println(m.cursorValue())
	} else {
		exit()
	}
}

// newInput returns a text input with no colors of its own: the prompt and
// text take the terminal's colors and the cursor is a reverse-video block.
func newInput() textinput.Model {
	in := textinput.New()
	st := in.Styles()
	st.Focused.Prompt = lipgloss.NewStyle()
	st.Blurred.Prompt = lipgloss.NewStyle()
	st.Blurred.Text = lipgloss.NewStyle()
	st.Cursor.Color = nil
	in.SetStyles(st)
	return in
}

type model struct {
	viewState
	termWidth, termHeight int
	eof                   bool
	suspending            bool
	showCursor            bool
	wrap                  bool
	collapsed             bool
	showShowSelector      bool
	showSizes             bool
	showLineNumbers       bool
	noMouse               bool // FX_NO_MOUSE: leave the mouse to the terminal
	sshSession            bool // the clipboard tool would reach the wrong machine
	fileName              string
	queryInput            textinput.Model
	queryInputOffset      int        // first rune of the query shown, when it is wider than the input
	query                 *queryRun  // running or last finished query, nil if none
	original              *savedView // saved original view while a query result is shown
	runningQueries        int        // engine goroutines still reading the original
	restoring             bool       // waiting for runningQueries to reach zero to restore the original
	livePreview           *queryRun  // running live preview, nil if none
	previewSeq            uint64     // increments with each keystroke to debounce previews
	queryHistory          []string   // applied queries, oldest first
	queryHistoryIndex     int        // browsed entry; len(queryHistory) means the draft
	queryHistoryDraft     string     // text typed before browsing history
	completion            completion // autocompletion of the query input
	gotoSymbolInput       textinput.Model
	commandInput          textinput.Model
	historyFile           string
	searchHistory         []string
	searchHistoryIndex    int
	searchHistoryDraft    string
	searchInput           textinput.Model
	searching             bool       // search in progress
	searchRun             *searchRun // the search running in the background
	searchID              uint64     // increments with each search to detect stale results
	yank                  bool
	showHelp              bool
	help                  viewport.Model
	showPreview           bool
	preview               viewport.Model
	previewValue          string
	previewSearchInput    textinput.Model
	previewSearchResults  []int
	previewSearchCursor   int
	printOnExit           bool
	printErrorOnExit      error
	spinner               spinner.Model
	deletePending         bool
	confirm               *confirmation // yes/no question in the command line, nil if none
	message               *message      // shown in the command line until the next key press
	rawModeOnEOF          bool          // stdin is piped, reapply raw mode once it is read
	loader                *loader       // reads the input, replaced on reload
	loadGen               uint64        // generation of loader, stale messages are dropped
	loadErr               error         // why the last reload failed, nil if the input is complete
	reloadPos             *reloadPos    // cursor position to restore after reload, nil if none
}

// viewState is the part of the model describing the displayed node list.
// While a query result is shown, the original's viewState is saved aside.
type viewState struct {
	head, top, bottom *Node
	cursor            int // cursor position [0, termHeight)
	totalLines        int
	locationHistory   []location
	locationIndex     int // position in locationHistory
	search            *search
	keysIndex         []string
	keysIndexNodes    []*Node
	fuzzyMatch        *fuzzy.Match
	queryErrors       map[*Node]struct{} // error lines in a query result
}

type location struct {
	head *Node
	node *Node
}

// nodeMsg, errorMsg and eofMsg carry the generation of the loader that
// read them; messages of a loader replaced by reload are stale.
type nodeMsg struct {
	node *Node
	gen  uint64
}

type errorMsg struct {
	err error
	gen uint64
}

type eofMsg struct {
	gen uint64
}

type searchResultMsg struct {
	id     uint64
	query  string
	search *search
}

type searchCancelledMsg struct {
	id uint64
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, m.loader.wait())
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer m.repairHead()
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.WindowSizeMsg:
		// A search in the background reads the list, which these may edit.
		// The user searches again.
		m.cancelSearch()
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.termWidth = msg.Width
		m.termHeight = msg.Height
		m.help.SetWidth(m.termWidth)
		m.help.SetHeight(m.termHeight - 1)
		m.preview.SetWidth(m.termWidth)
		m.preview.SetHeight(m.termHeight - 1)
		if m.wrap {
			Wrap(m.top, m.viewWidth())
		}
		m.repairHead()
		m.redoSearch()

	case tea.ModeReportMsg:
		// The renderer measures grapheme clusters once the terminal reports
		// mode 2027, with the same values Bubble Tea checks; wrap to match.
		if msg.Mode == ansi.ModeUnicodeCore &&
			(msg.Value == ansi.ModeReset || msg.Value == ansi.ModeSet || msg.Value == ansi.ModePermanentlySet) &&
			termwidth.Method() != ansi.GraphemeWidth {
			termwidth.SetMethod(ansi.GraphemeWidth)
			m.cancelSearch() // a search in the background reads the list
			if m.wrap {
				Wrap(m.top, m.viewWidth())
			}
			m.repairHead()
			m.redoSearch()
		}

	case eofMsg:
		if msg.gen != m.loadGen {
			return m, nil
		}
		m.setEOF()
		if m.rawModeOnEOF {
			// Reapply raw mode after the process piping to fx exits. Done
			// inside Update so it can't race with bubbletea restoring the
			// terminal on exit.
			m.rawModeOnEOF = false
			reapplyRawMode()
		}
		return m, nil

	case errorMsg:
		if msg.gen != m.loadGen {
			return m, nil
		}
		if m.loadGen > 0 {
			// A reloaded file may be mid-write; keep fx open to reload again.
			m.showReloadError(msg.err)
			return m, nil
		}
		m.printErrorOnExit = msg.err
		return m, tea.Quit

	case nodeMsg:
		if msg.gen != m.loadGen {
			return m, nil
		}
		if m.original != nil {
			m.appendOriginal(msg.node)
			return m, tea.Batch(m.completionDocsArrived(), m.loader.wait())
		}
		m.appendNode(msg.node)
		m.totalLines = int(msg.node.Bottom().LineNumber)
		m.restoreReloadPosition(msg.node)
		return m, tea.Batch(m.completionDocsArrived(), m.loader.wait())

	case queryResultMsg:
		return m, m.handleQueryResult(msg)

	case queryErrorMsg:
		return m, m.handleQueryError(msg)

	case queryDoneMsg:
		return m, m.handleQueryDone(msg)

	case shellDoneMsg:
		return m, m.shellDone(msg)

	case previewTickMsg:
		return m, m.handlePreviewTick(msg)

	case completeTickMsg:
		return m, m.handleCompleteTick(msg)

	case completeEngineMsg:
		m.handleCompleteEngine(msg)
		return m, nil

	case completeStreamMsg:
		return m, m.handleCompleteStream()

	case spinner.TickMsg:
		if !m.eof || m.searching || m.restoring {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}

	case searchResultMsg:
		if msg.id != m.searchID {
			return m, nil
		}
		m.searching = false
		m.searchRun = nil
		if msg.search != nil {
			m.search = msg.search
			m.selectSearchResult(0)
		}
		return m, nil

	case searchCancelledMsg:
		if msg.id != m.searchID {
			return m, nil
		}
		m.searching = false
		m.searchRun = nil
		return m, nil

	case tea.ResumeMsg:
		m.suspending = false
		return m, nil
	}

	if m.showHelp {
		return m.handleHelpKey(msg)
	}

	if m.showPreview {
		return m.handlePreviewKey(msg)
	}

	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		if !m.mouseEvent(msg) {
			return m, nil
		}
		switch msg.Button {
		case tea.MouseWheelUp:
			m.up()
		case tea.MouseWheelDown:
			m.down()
		}

	case tea.MouseClickMsg:
		if !m.mouseEvent(msg) {
			return m, nil
		}
		if msg.Button == tea.MouseLeft {
			m.showCursor = true
			if msg.Y < m.viewHeight() {
				if m.cursor == msg.Y {
					to, ok := m.cursorPointsTo()
					if ok {
						if to.IsCollapsed() {
							to.Expand()
						} else {
							to.Collapse()
						}

						value, isRef := isRefNode(to)
						if isRef {
							refPath, ok := jsonpath.ParseSchemaRef(value)
							if ok {
								m.selectNode(m.findByPath(refPath))
								m.recordHistory()
							}
						}
					}
				} else {
					to := m.at(msg.Y)
					if to != nil {
						m.cursor = msg.Y
						if to.IsCollapsed() {
							to.Expand()
						}
					}
				}
				m.recordHistory()
			}
		}

	case tea.PasteMsg:
		return m, m.handlePaste(msg)

	case tea.KeyPressMsg:
		m.message = nil
		// Quit on Ctrl-C, no matter what.
		if key.Matches(msg, ctrlC) {
			return m, tea.Quit
		}

		if m.confirm != nil {
			return m.handleConfirmKey(msg)
		}
		if m.queryInput.Focused() {
			return m.handleQueryKey(msg)
		}
		if m.commandInput.Focused() {
			return m.handleCommandKey(msg)
		}
		if m.searchInput.Focused() {
			return m.handleSearchKey(msg)
		}
		if m.gotoSymbolInput.Focused() {
			return m.handleGotoSymbolKey(msg)
		}
		if m.yank {
			return m.handleYankKey(msg)
		}
		if m.showShowSelector {
			return m.handleShowSelectorKey(msg)
		}
		return m.handleKey(msg)
	}
	return m, nil
}

// mouseEvent does the bookkeeping shared by all mouse messages and reports
// whether the event should be handled. A pending question swallows it.
func (m *model) mouseEvent(msg tea.Msg) bool {
	if m.confirm != nil {
		return false // Only a key answers the question.
	}
	m.reloadPos = nil // The user moved on, don't jump back.
	m.message = nil
	m.handlePendingDelete(msg)
	return true
}

func (m *model) handleQueryKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case msg.String() == "esc":
		// Cancel like search: drop the query and restore the original.
		m.showCursor = true
		m.queryInput.Blur()
		m.cancelPreview()
		m.stopCompletion()
		m.queryInput.SetValue("")
		cmd = m.clearQuery()

	case msg.String() == "enter":
		m.showCursor = true
		m.queryInput.Blur()
		m.cancelPreview()
		m.stopCompletion()
		m.addQueryHistory(m.queryInput.Value())
		cmd = m.doQuery(m.queryInput.Value())

	case msg.String() == "up":
		m.queryHistoryPrev()
		cmd = m.updateCompletion()

	case msg.String() == "down":
		m.queryHistoryNext()
		cmd = m.updateCompletion()

	case msg.String() == "tab":
		cmd = m.completeKey(+1)

	case msg.String() == "shift+tab":
		cmd = m.completeKey(-1)

	default:
		if msg.String() == "right" || msg.String() == "end" || msg.String() == "ctrl+e" {
			if cmd, ok := m.acceptGhost(); ok {
				return m, cmd
			}
		}
		cmd = m.editQuery(msg)
	}
	return m, cmd
}

// editQuery passes msg to the query input and schedules the preview and
// completion updates the edit calls for.
func (m *model) editQuery(msg tea.Msg) tea.Cmd {
	before, pos := m.queryInput.Value(), m.queryInput.Position()
	var cmd tea.Cmd
	m.queryInput, cmd = m.queryInput.Update(msg)
	if m.queryInput.Value() != before {
		cmd = tea.Batch(cmd, m.schedulePreview())
	}
	if m.queryInput.Value() != before || m.queryInput.Position() != pos || m.completion.menu {
		cmd = tea.Batch(cmd, m.updateCompletion())
	}
	return cmd
}

// handlePaste inserts pasted text into the focused input, if any.
func (m *model) handlePaste(msg tea.PasteMsg) tea.Cmd {
	if m.confirm != nil {
		return nil
	}
	var cmd tea.Cmd
	switch {
	case m.queryInput.Focused():
		cmd = m.editQuery(msg)
	case m.commandInput.Focused():
		m.commandInput, cmd = m.commandInput.Update(msg)
	case m.searchInput.Focused():
		m.searchInput, cmd = m.searchInput.Update(msg)
	case m.gotoSymbolInput.Focused():
		cmd = m.editGotoSymbol(msg)
	}
	return cmd
}

func (m *model) handleHelpKey(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if msg, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(msg, keyMap.Quit), key.Matches(msg, keyMap.Help), key.Matches(msg, escKey):
			m.showHelp = false
		}
	}
	m.help, cmd = m.help.Update(msg)
	return m, cmd
}

func (m *model) handleCommandKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case msg.String() == "esc":
		m.commandInput.Blur()
		m.commandInput.SetValue("")
		m.showCursor = true

	case msg.String() == "enter":
		m.commandInput.Blur()
		command := m.commandInput.Value()
		m.commandInput.SetValue("")
		return m.runCommand(command)

	default:
		m.commandInput, cmd = m.commandInput.Update(msg)
	}
	return m, cmd
}

func (m *model) handleSearchKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case msg.String() == "esc":
		m.cancelSearch()
		m.search = newSearch()
		m.searchInput.Blur()
		m.searchInput.SetValue("")
		m.showCursor = true

	case msg.String() == "enter":
		m.searchInput.Blur()
		m.addSearchHistory(m.searchInput.Value())
		m.cancelSearch()
		m.search = newSearch()
		return m, m.doSearch(m.searchInput.Value())

	case msg.String() == "up":
		m.searchHistoryPrev()

	case msg.String() == "down":
		m.searchHistoryNext()

	default:
		m.searchInput, cmd = m.searchInput.Update(msg)
	}
	return m, cmd
}

func (m *model) handleGotoSymbolKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg.String() {
	case "esc", "enter", "up", "down":
		m.gotoSymbolInput.Blur()
		m.gotoSymbolInput.SetValue("")
		m.recordHistory()

	default:
		cmd = m.editGotoSymbol(msg)
	}

	switch msg.String() {
	case "up":
		m.up()

	case "down":
		m.down()
	}

	return m, cmd
}

// editGotoSymbol passes msg to the goto-symbol input and jumps to the best
// fuzzy match of its value.
func (m *model) editGotoSymbol(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.gotoSymbolInput, cmd = m.gotoSymbolInput.Update(msg)
	pattern := []rune(m.gotoSymbolInput.Value())
	found := fuzzy.Find(pattern, m.keysIndex)
	if found != nil {
		m.fuzzyMatch = found
		m.selectNode(m.keysIndexNodes[found.Index])
	}
	return cmd
}

func (m *model) handleYankKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case key.Matches(msg, yankPath):
		cmd = m.copy(m.cursorPath())
	case key.Matches(msg, yankKey):
		cmd = m.copy(m.cursorKey())
	case key.Matches(msg, yankValueY, yankValueV):
		cmd = m.copy(m.cursorValue())
	case key.Matches(msg, yankKeyValue):
		cmd = m.copy(m.cursorKey() + ": " + m.cursorValue())
	}
	m.yank = false
	return m, cmd
}

// copy puts text on the clipboard. OSC52 goes to the terminal the user looks
// at, so it works over ssh and in sandboxes; locally the system clipboard
// tool is also used, for terminals without OSC52.
func (m *model) copy(text string) tea.Cmd {
	cmds := []tea.Cmd{tea.SetClipboard(text)}
	if !m.sshSession {
		// Off the event loop: the tool may be slow to start or to fail.
		cmds = append(cmds, func() tea.Msg {
			_ = clipboard.WriteAll(text)
			return nil
		})
	}
	return tea.Batch(cmds...)
}

func (m *model) handleShowSelectorKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, showSizes):
		m.showSizes = !m.showSizes
	case key.Matches(msg, showLineNumbers):
		m.showLineNumbers = !m.showLineNumbers
		if m.wrap {
			// The line numbers take width from the strings.
			Wrap(m.top, m.viewWidth())
		}
		m.redoSearch()
	}
	m.showShowSelector = false
	return m, nil
}

func (m *model) handlePendingDelete(msg tea.Msg) {
	// Handle potential 'dd' sequence for delete
	if m.deletePending {
		if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
			if key.Matches(keyMsg, keyMap.Delete) {
				m.deleteAtCursor()
				m.deletePending = true
				return
			}
		}
		m.deletePending = false
	}
}

func (m *model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.reloadPos = nil // The user moved on, don't jump back.
	m.handlePendingDelete(msg)

	switch {
	case key.Matches(msg, keyMap.Suspend):
		m.suspending = true
		return m, tea.Suspend

	case key.Matches(msg, keyMap.Quit):
		return m, tea.Quit

	case key.Matches(msg, keyMap.Help):
		m.help.SetContent(help(keyMap))
		m.showHelp = true

	case key.Matches(msg, keyMap.Up):
		m.up()

	case key.Matches(msg, keyMap.Down):
		m.down()

	case key.Matches(msg, keyMap.PageUp):
		m.cursor = m.viewHeight() - 1
		m.showCursor = true
		m.scrollBackward(max(0, m.viewHeight()-2))
		m.scrollIntoView() // As the cursor is at the bottom, and it may be empty.
		m.recordHistory()

	case key.Matches(msg, keyMap.PageDown):
		m.cursor = 0
		m.showCursor = true
		m.scrollForward(max(0, m.viewHeight()-2))
		m.recordHistory()

	case key.Matches(msg, keyMap.HalfPageUp):
		m.showCursor = true
		m.scrollBackward(m.viewHeight() / 2)
		m.scrollIntoView() // As the cursor stays at the same position, and it may be empty.
		m.recordHistory()

	case key.Matches(msg, keyMap.HalfPageDown):
		m.showCursor = true
		m.scrollForward(m.viewHeight() / 2)
		m.scrollIntoView() // As the cursor stays at the same position, and it may be empty.
		m.recordHistory()

	case key.Matches(msg, keyMap.ScrollUp):
		m.showCursor = true
		m.scrollUp()
		m.recordHistory()

	case key.Matches(msg, keyMap.ScrollDown):
		m.showCursor = true
		m.scrollDown()
		m.recordHistory()

	case key.Matches(msg, keyMap.GotoTop):
		m.head = m.top
		m.cursor = 0
		m.showCursor = true
		m.recordHistory()

	case key.Matches(msg, keyMap.GotoBottom):
		m.scrollToBottom()
		m.recordHistory()

	case key.Matches(msg, keyMap.NextSibling):
		pointsTo, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		var nextSibling *Node
		if pointsTo.End != nil && pointsTo.End.Next != nil {
			nextSibling = pointsTo.End.Next
		} else if pointsTo.ChunkEnd != nil && pointsTo.ChunkEnd.Next != nil {
			nextSibling = pointsTo.ChunkEnd.Next
		} else {
			nextSibling = pointsTo.Next
		}
		if nextSibling != nil {
			m.selectNode(nextSibling)
		}
		m.recordHistory()

	case key.Matches(msg, keyMap.PrevSibling):
		pointsTo, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		var prevSibling *Node
		parent := pointsTo.Parent
		if parent != nil && parent.End == pointsTo {
			prevSibling = parent
		} else if pointsTo.Prev != nil {
			prevSibling = pointsTo.Prev
			parent := prevSibling.Parent
			if parent != nil && parent.End == prevSibling {
				prevSibling = parent
			} else if prevSibling.Chunk != "" {
				prevSibling = parent
			}
		}
		if prevSibling != nil {
			m.selectNode(prevSibling)
		}
		m.recordHistory()

	case key.Matches(msg, keyMap.MatchBracket):
		pointsTo, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		if pointsTo.Chunk != "" && pointsTo.Parent != nil && pointsTo.Parent.ChunkEnd != nil {
			pointsTo = pointsTo.Parent // Wrapped string chunk.
		}
		var match *Node
		parent := pointsTo.Parent
		if pointsTo.End != nil {
			match = pointsTo.End
		} else if parent != nil && parent.End == pointsTo {
			match = parent
		} else if parent != nil {
			match = parent.End
		}
		if match != nil {
			m.selectNode(match)
		}
		m.recordHistory()

	case key.Matches(msg, keyMap.Collapse):
		n, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		if n.HasChildren() && !n.IsCollapsed() {
			n.Collapse()
		} else {
			if n.Parent != nil {
				n = n.Parent
			}
		}
		m.selectNode(n)
		m.recordHistory()

	case key.Matches(msg, keyMap.Expand):
		n, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		n.Expand()
		m.showCursor = true

	case key.Matches(msg, keyMap.CollapseRecursively):
		n, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		if n.HasChildren() {
			n.CollapseRecursively()
		}
		m.showCursor = true

	case key.Matches(msg, keyMap.ExpandRecursively):
		n, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		if n.HasChildren() {
			n.ExpandRecursively(0, math.MaxInt)
		}
		m.showCursor = true

	case key.Matches(msg, keyMap.CollapseAll):
		at, ok := m.cursorPointsTo()
		if ok {
			m.collapsed = true
			n := m.top
			for n != nil {
				if n.Kind != Err {
					n.CollapseRecursively()
				}
				if n.End == nil {
					n = nil
				} else {
					n = n.End.Next
				}
			}
			m.repairHead()
			m.selectNode(at.Root())
			m.recordHistory()
		}

	case key.Matches(msg, keyMap.ExpandAll):
		at, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		m.collapsed = false
		n := m.top
		for n != nil {
			n.ExpandRecursively(0, math.MaxInt)
			if n.End == nil {
				n = nil
			} else {
				n = n.End.Next
			}
		}
		m.selectNode(at)

	case key.Matches(msg, keyMap.CollapseLevel):
		at, ok := m.cursorPointsTo()
		if ok && at.HasChildren() {
			toLevel, _ := strconv.Atoi(msg.String())
			at.CollapseRecursively()
			at.ExpandRecursively(0, toLevel)
			m.showCursor = true
		}

	case key.Matches(msg, keyMap.ToggleWrap):
		at, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		m.wrap = !m.wrap
		if m.wrap {
			Wrap(m.top, m.viewWidth())
		} else {
			DropWrapAll(m.top)
		}
		m.repairHead()
		if at.Chunk != "" && at.Value == "" {
			at = at.Parent
		}
		m.redoSearch()
		m.selectNode(at)

	case key.Matches(msg, keyMap.ShowSelector):
		m.showShowSelector = true

	case key.Matches(msg, keyMap.Yank):
		m.yank = true

	case key.Matches(msg, keyMap.Preview):
		m.showPreview = true
		value := m.cursorValue()
		var view string
		if decodedValue, err := base64.StdEncoding.DecodeString(value); err == nil {
			img, err := utils.DrawImage(bytes.NewReader(decodedValue), m.termWidth, m.termHeight)
			if err == nil {
				view = strings.TrimRight(img, "\n")
			}
		}
		if view == "" {
			view = lipgloss.NewStyle().Width(m.termWidth).Render(value)
		}
		m.previewValue = value
		m.previewSearchInput.SetValue("")
		m.previewSearchResults = nil
		m.previewSearchCursor = -1
		m.preview.SetContent(view)
		m.preview.GotoTop()

	case key.Matches(msg, keyMap.Print):
		return m, m.print()

	case key.Matches(msg, keyMap.Reload):
		return m, m.reload()

	case key.Matches(msg, keyMap.GotoSymbol):
		m.gotoSymbolInput.CursorEnd()
		m.gotoSymbolInput.SetWidth(m.termWidth - 2) // -1 for the prompt, -1 for the cursor
		m.gotoSymbolInput.Focus()
		m.createKeysIndex()

	case key.Matches(msg, keyMap.GotoRef):
		at, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		value, isRef := isRefNode(at)
		if isRef {
			refPath, ok := jsonpath.ParseSchemaRef(value)
			if ok {
				m.selectNode(m.findByPath(refPath))
				m.recordHistory()
			}
		}

	case key.Matches(msg, keyMap.CommandLine):
		m.commandInput.CursorEnd()
		m.commandInput.SetWidth(m.termWidth - 2) // -1 for the prompt, -1 for the cursor
		m.commandInput.Focus()

	case key.Matches(msg, keyMap.Search):
		m.searchHistoryIndex = len(m.searchHistory)
		m.searchInput.CursorEnd()
		m.searchInput.SetWidth(m.termWidth - 2) // -1 for the prompt, -1 for the cursor
		m.searchInput.Focus()

	case key.Matches(msg, keyMap.SearchNext):
		m.selectSearchResult(m.search.cursor + 1)
		m.recordHistory()

	case key.Matches(msg, keyMap.SearchPrev):
		m.selectSearchResult(m.search.cursor - 1)
		m.recordHistory()

	case key.Matches(msg, keyMap.GoBack):
		at, ok := m.cursorPointsTo()
		if !ok {
			return m, nil
		}
		// Skip the current location, and locations deleted since.
		i := m.locationIndex - 1
		for i >= 0 && (m.locationHistory[i].node == at || !m.locationHistory[i].node.InDocument()) {
			i--
		}
		if i >= 0 {
			m.locationIndex = i
			m.goToLocation(m.locationHistory[i])
		}

	case key.Matches(msg, keyMap.GoForward):
		i := m.locationIndex + 1
		for i < len(m.locationHistory) && !m.locationHistory[i].node.InDocument() {
			i++
		}
		if i < len(m.locationHistory) {
			m.locationIndex = i
			m.goToLocation(m.locationHistory[i])
		}

	case key.Matches(msg, keyMap.Delete):
		m.deletePending = true

	case key.Matches(msg, keyMap.Query):
		m.showCursor = false
		m.queryInput.CursorEnd()
		m.queryInput.SetWidth(m.termWidth - 1) // -1 for the cursor
		if m.queryInput.Value() == "" {
			m.queryInput.SetValue(".")
		}
		m.queryHistoryIndex = len(m.queryHistory)
		m.queryInput.Focus()
		return m, m.resetCompletion()
	}
	return m, nil
}

func (m *model) up() {
	if m.head == nil {
		return
	}
	m.showCursor = true
	m.cursor--
	if m.cursor < 0 {
		m.cursor = 0
		if m.head.Prev != nil {
			m.head = m.head.Prev
		}
	}
}

func (m *model) down() {
	if m.head == nil {
		return
	}
	m.showCursor = true
	m.cursor++
	_, ok := m.cursorPointsTo()
	if !ok {
		m.cursor--
		return
	}
	if m.cursor >= m.viewHeight() {
		m.cursor = m.viewHeight() - 1
		if m.head.Next != nil {
			m.head = m.head.Next
		}
	}
}

// goToLocation selects the node of loc, scrolled as it was if its head is
// still in the document.
func (m *model) goToLocation(loc location) {
	if loc.head.InDocument() {
		m.selectNode(loc.head)
	}
	m.selectNode(loc.node)
}

func (m *model) recordHistory() {
	at, ok := m.cursorPointsTo()
	if !ok {
		return
	}
	if at.Chunk != "" && at.Value == "" {
		// We at the wrapped string, save the location of the original string node.
		at = at.Parent
	}
	if len(m.locationHistory) > 0 && m.locationHistory[len(m.locationHistory)-1].node == at {
		return
	}
	if m.locationIndex < len(m.locationHistory) {
		m.locationHistory = m.locationHistory[:m.locationIndex+1]
	}
	m.locationHistory = append(m.locationHistory, location{
		head: m.head,
		node: at,
	})
	m.locationIndex = len(m.locationHistory)
}

// appendNode attaches a new top-level document to the displayed list.
func (m *model) appendNode(node *Node) {
	if m.wrap {
		Wrap(node, m.viewWidth())
	}
	if m.collapsed {
		node.CollapseRecursively()
	}

	if m.head == nil {
		m.head = node
		m.top = node
		m.bottom = node
	} else {
		to, ok := m.cursorPointsTo()
		// Follow the input at the bottom, unless a reload restores the cursor.
		scrollToBottom := ok && to == m.bottom.Bottom() && !m.reloading()
		node.Index = -1 // To fix the statusbar path (to show .key instead of [0].key).
		m.bottom.Adjacent(node)
		m.bottom = node
		if scrollToBottom {
			m.scrollToBottom()
		}
	}
}

func (m *model) scrollToBottom() {
	if m.bottom == nil {
		return
	}
	m.head = m.bottom.Bottom()
	m.cursor = 0
	m.showCursor = true
	m.scrollIntoView()
}

func (m *model) visibleLines() int {
	visibleLines := 0
	n := m.head
	for n != nil && visibleLines < m.viewHeight() {
		visibleLines++
		n = n.Next
	}
	return visibleLines
}

func (m *model) scrollIntoView() {
	if m.head == nil {
		return
	}
	visibleLines := m.visibleLines()
	if m.cursor >= visibleLines {
		m.cursor = visibleLines - 1
	}
	for visibleLines < m.viewHeight() && m.head.Prev != nil {
		visibleLines++
		m.cursor++
		m.head = m.head.Prev
	}
}

func (m *model) scrollBackward(lines int) {
	if m.head == nil {
		return
	}
	it := m.head
	for it.Prev != nil {
		it = it.Prev
		if lines--; lines == 0 {
			break
		}
	}
	m.head = it
}

func (m *model) scrollForward(lines int) {
	if m.head == nil {
		return
	}
	it := m.head
	for it.Next != nil {
		it = it.Next
		if lines--; lines == 0 {
			break
		}
	}
	m.head = it
}

// scrollUp moves the view one line backward. The cursor stays on the same
// node unless that would push it below the view, like Ctrl-Y in vim.
func (m *model) scrollUp() {
	if m.head == nil || m.head.Prev == nil {
		return
	}
	m.head = m.head.Prev
	if m.cursor < m.viewHeight()-1 {
		m.cursor++
	}
}

// scrollDown moves the view one line forward. The cursor stays on the same
// node unless that would push it above the view, like Ctrl-E in vim.
func (m *model) scrollDown() {
	if m.head == nil || m.head.Next == nil {
		return
	}
	m.head = m.head.Next
	if m.cursor > 0 {
		m.cursor--
	}
}

func (m *model) prettyKey(node *Node, selected bool) []byte {
	b := node.Key

	style := theme.CurrentTheme.Key
	if selected {
		style = theme.CurrentTheme.Cursor
	}

	if indexes, ok := m.search.keys[node]; ok {
		var out []byte
		for i, p := range splitByIndexes(b, indexes) {
			if i%2 == 0 {
				out = append(out, style(p.b)...)
			} else if p.index == m.search.cursor {
				out = append(out, theme.CurrentTheme.Cursor(p.b)...)
			} else {
				out = append(out, theme.CurrentTheme.Search(p.b)...)
			}
		}
		return out
	} else {
		return []byte(style(b))
	}
}

func (m *model) prettyPrint(node *Node, isSelected, isRef bool) string {
	var s string
	if node.Chunk != "" {
		s = node.Chunk
	} else {
		s = node.Value
	}

	if len(s) == 0 {
		if isSelected {
			return theme.CurrentTheme.Cursor(" ")
		} else {
			return s
		}
	}

	var style theme.Color

	if isSelected {
		style = theme.CurrentTheme.Cursor
	} else {
		style = theme.Value(node.Kind)
	}

	if isRef {
		style = theme.CurrentTheme.Ref
	}

	if indexes, ok := m.search.values[node]; ok {
		var out strings.Builder
		for i, p := range splitByIndexes(s, indexes) {
			if i%2 == 0 {
				out.WriteString(style(p.b))
			} else if p.index == m.search.cursor {
				out.WriteString(theme.CurrentTheme.Cursor(p.b))
			} else {
				out.WriteString(theme.CurrentTheme.Search(p.b))
			}
		}
		return out.String()
	} else {
		return style(s)
	}
}

func (m *model) viewWidth() int {
	width := m.termWidth
	if m.showLineNumbers {
		width -= len(strconv.Itoa(m.totalLines))
		width -= 2 // For margin between line numbers and JSON.
	}
	return width
}

func (m *model) viewHeight() int {
	if m.gotoSymbolInput.Focused() {
		return m.termHeight - 2
	}
	if m.commandInput.Focused() || m.confirm != nil || m.message != nil {
		return m.termHeight - 2
	}
	if m.searchInput.Focused() || m.searchInput.Value() != "" {
		return m.termHeight - 2
	}
	if m.queryInput.Focused() || m.queryInput.Value() != "" {
		return m.termHeight - 2 - m.completionRows()
	}
	if m.yank {
		return m.termHeight - 2
	}
	if m.showShowSelector {
		return m.termHeight - 2
	}
	return m.termHeight - 1
}

func (m *model) cursorPointsTo() (*Node, bool) {
	n := m.at(m.cursor)
	return n, n != nil
}

func (m *model) at(pos int) *Node {
	head := m.head
	for i := 0; i < pos; i++ {
		if head == nil {
			break
		}
		head = head.Next
	}
	return head
}

func (m *model) nodeInsideView(n *Node) bool {
	if n == nil {
		return false
	}
	head := m.head
	for i := 0; i < m.viewHeight(); i++ {
		if head == nil {
			break
		}
		if head == n {
			return true
		}
		head = head.Next
	}
	return false
}

func (m *model) selectNodeInView(n *Node) {
	head := m.head
	for i := 0; i < m.viewHeight(); i++ {
		if head == nil {
			break
		}
		if head == n {
			m.cursor = i
			return
		}
		head = head.Next
	}
}

// repairHead moves the first displayed line back into the list when it is
// no longer a line of it: hidden by collapsing, deleted, or a wrap chunk
// dropped by re-wrapping. Rendering and scrolling walk the list from head,
// and a stale head walks nodes that are not linked, or loops.
func (m *model) repairHead() {
	if m.head == nil || m.head.IsLinked() {
		if m.head == nil {
			m.head = m.top
		}
		return
	}
	// The cursor is a row below head: keep it on its node if that is
	// still displayed, as moving head shifts every row.
	at, ok := m.cursorPointsTo()
	h := m.head
	for h != nil && !h.IsLinked() {
		switch {
		case h.HiddenBy() != nil:
			h = h.HiddenBy()
		case h.IsWrap():
			h = h.Parent
		default:
			h = h.Prev // Deleted: its Prev was the line before it.
		}
	}
	if h == nil {
		h = m.top
	}
	m.head = h
	if ok && at.IsLinked() {
		showCursor := m.showCursor
		m.selectNode(at)
		m.showCursor = showCursor
	}
}

func (m *model) selectNode(n *Node) {
	if n == nil {
		return
	}
	m.showCursor = true
	if m.nodeInsideView(n) {
		m.selectNodeInView(n)
		m.scrollIntoView()
	} else {
		m.cursor = 0
		m.head = n
		{
			parent := n.Parent
			for parent != nil {
				parent.Expand()
				parent = parent.Parent
			}
		}
		m.centerLine(n)
		m.scrollIntoView()
	}
}

func (m *model) cursorPath() string {
	at, ok := m.cursorPointsTo()
	if !ok {
		return ""
	}
	path := ""
	for at != nil {
		if at.Prev != nil {
			if at.Chunk != "" && at.Value == "" {
				at = at.Parent
			}
			if at.Key != "" {
				quoted := at.Key
				unquoted, err := strconv.Unquote(quoted)
				if err == nil && jsonpath.Identifier.MatchString(unquoted) {
					path = "." + unquoted + path
				} else {
					path = "[" + quoted + "]" + path
				}
			} else if at.Index >= 0 {
				path = "[" + strconv.Itoa(int(at.Index)) + "]" + path
			}
		}
		at = at.Parent
	}
	return path
}

func (m *model) cursorValue() string {
	at, ok := m.cursorPointsTo()
	if !ok {
		return ""
	}
	parent := at.Parent
	if parent != nil {
		// wrapped string part
		if at.Chunk != "" && at.Value == "" {
			at = parent
		}
		if len(at.Value) >= 1 && (at.Value[0] == '}' || at.Value[0] == ']') {
			at = parent
		}
	}

	if at.Kind == String {
		str, err := utils.Unquote(at.Value)
		if err == nil {
			return str
		}
		return at.Value
	}

	var out strings.Builder
	out.WriteString(at.Value)
	out.WriteString("\n")
	if at.HasChildren() {
		it := at.Next
		if at.IsCollapsed() {
			it = at.Collapsed
		}
		for it != nil {
			out.WriteString(strings.Repeat("  ", int(it.Depth-at.Depth)))
			if it.Key != "" {
				out.WriteString(it.Key)
				out.WriteString(": ")
			}
			if it.Value != "" {
				out.WriteString(it.Value)
			}
			if it == at.End {
				break
			}
			if it.Comma {
				out.WriteString(",")
			}
			out.WriteString("\n")
			if it.ChunkEnd != nil {
				it = it.ChunkEnd.Next
			} else if it.IsCollapsed() {
				it = it.Collapsed
			} else {
				it = it.Next
			}
		}
	}
	return out.String()
}

func (m *model) cursorKey() string {
	at, ok := m.cursorPointsTo()
	if !ok {
		return ""
	}
	if at.IsWrap() {
		at = at.Parent
	}
	if at.Key != "" {
		var v string
		_ = json.Unmarshal([]byte(at.Key), &v)
		return v
	}
	return strconv.Itoa(int(at.Index))
}

func (m *model) findByPath(path []any) *Node {
	n := m.currentTopNode()
	return n.FindByPath(path)
}

func (m *model) currentTopNode() *Node {
	at, ok := m.cursorPointsTo()
	if !ok {
		return nil
	}
	for at.Parent != nil {
		at = at.Parent
	}
	return at
}

func (m *model) createKeysIndex() {
	at, ok := m.cursorPointsTo()
	if !ok {
		return
	}
	root := at.Root()
	if root == nil {
		return
	}
	paths := make([]string, 0, 100_000)
	nodes := make([]*Node, 0, 100_000)

	root.Paths(&paths, &nodes)

	m.keysIndex = paths
	m.keysIndexNodes = nodes
	m.fuzzyMatch = nil
}

func (m *model) dig(v string) *Node {
	p, ok := jsonpath.Split(v)
	if !ok {
		return nil
	}
	at := m.findByPath(p)
	if at != nil {
		return at
	}

	lastPart := p[len(p)-1]
	searchTerm, ok := lastPart.(string)
	if !ok {
		return nil
	}
	p = p[:len(p)-1]

	at = m.findByPath(p)
	if at == nil {
		return nil
	}

	keys, nodes := at.Children()

	found := fuzzy.Find([]rune(searchTerm), keys)
	if found == nil {
		return nil
	}

	return nodes[found.Index]
}

func (m *model) print() tea.Cmd {
	m.printOnExit = true
	return tea.Quit
}

// deleteAtCursor deletes the current key/value (node) from the view structure.
func (m *model) deleteAtCursor() {
	at, ok := m.cursorPointsTo()
	if !ok || at == nil {
		return
	}
	if next, ok := DeleteNode(at); ok {
		m.repairHead()
		m.selectNode(next)
		m.recordHistory()
	}
}
