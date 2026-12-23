package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/shootercheng/disk/v3/internal/tools"
	"github.com/shootercheng/disk/v3/pkg/constants"
	"github.com/shootercheng/disk/v3/pkg/locales"
)

var (
	methodType string
	toolName   string
	toolArgs   string
	allowRoot  string
)

func init() {
	flag.StringVar(&methodType, "m", "info", "Execution method: info")
	flag.StringVar(&toolName, "tool", "", "Tool name for -m=call (disk_scan or disk_delete)")
	flag.StringVar(&toolArgs, "args", "{}", "JSON arguments for -m=call")
	flag.StringVar(&allowRoot, "allow-root", "", "Restrict mcp/call operations to this root directory")
}

func printOpenAITools() {
	data, err := json.MarshalIndent(tools.OpenAITools(), "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to marshal tool schemas: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func callTool() {
	if toolName == "" {
		fmt.Fprintln(os.Stderr, "Parameter -tool is required for -m=call")
		os.Exit(1)
	}
	exec := tools.NewExecutor(allowRoot)
	res, err := exec.Execute(toolName, json.RawMessage(toolArgs))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Tool execution failed: %v\n", err)
		os.Exit(1)
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to marshal tool result: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(data))
}

func main() {
	flag.Parse()

	if len(os.Args) <= 1 {
		fmt.Fprintln(os.Stderr, locales.GetMsg(constants.MAIN_ENTER_PARAMS_KEY))
		flag.PrintDefaults()
		os.Exit(1)
	}

	switch methodType {
	case "info":
		printOpenAITools()
	case "call":
		callTool()
	default:
		fmt.Println(locales.GetMsg(constants.MAIN_METHOD_ERROR_KEY))
		os.Exit(1)
	}
}
