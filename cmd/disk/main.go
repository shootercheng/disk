package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shootercheng/disk/v3/internal/advisor"
	"github.com/shootercheng/disk/v3/internal/clean"
	"github.com/shootercheng/disk/v3/internal/scan"
	"github.com/shootercheng/disk/v3/internal/usage"
	"github.com/shootercheng/disk/v3/pkg/constants"
	"github.com/shootercheng/disk/v3/pkg/locales"
	"github.com/shootercheng/disk/v3/pkg/system"
)

var (
	methodType    string
	rootPath      string
	outputPath    string
	thresholdByte int64
	parallelism   int
	language      string
	advicePath    string
	usageType     string
)

func init() {
	flag.StringVar(&methodType, "m", "scan", "Execution method: scan, advisor, clean")
	flag.StringVar(&rootPath, "r", "", "Scan root path")
	flag.StringVar(&outputPath, "o", "scan.txt", "Scan output file")
	flag.Int64Var(&thresholdByte, "t", 1024*1024*1024, "File size threshold")
	flag.IntVar(&parallelism, "j", 1, "Maximum number of parallel scan workers (1 uses the original scanner)")
	flag.StringVar(&language, "l", "en", "Language environment")
	flag.StringVar(&advicePath, "a", "", "AI advice JSON file (default advice.json in advisor mode)")
	flag.StringVar(&usageType, "u", "logical", "File size statistics type (default `logical` size)")
}

func loadLanguage() {
	setLang := constants.LANG_EN
	for _, config := range locales.SUPPORT_LANGUAGE {
		if config == language {
			setLang = config
			break
		}
	}
	locales.LoadLocales(setLang)
}

func delExistsFile(filePath string) {
	outPutFile, err := os.Stat(filePath)
	if err == nil {
		if !outPutFile.IsDir() {
			err := os.Remove(filePath)
			if err != nil {
				fmt.Printf(locales.GetMsg(constants.MAIN_DELETE_FILE_FAIL_KEY), filePath, err.Error())
			} else {
				fmt.Printf(locales.GetMsg(constants.MAIN_DELETE_SCAN_FILE_SUCCESS_KEY), filePath)
			}
		}
	}
}

func scanFile() {
	if rootPath == "" {
		fmt.Fprintln(os.Stderr, locales.GetMsg(constants.MAIN_ROOT_PATH_EMPTY_KEY))
		os.Exit(1)
	}
	formatPath, found := strings.CutSuffix(rootPath, system.FileSeparator)
	if found {
		rootPath = formatPath
	}
	if outputPath == "" {
		fmt.Fprintln(os.Stderr, locales.GetMsg(constants.MAIN_OUTPUT_FILE_EMPTY_KEY))
		os.Exit(1)
	}
	if parallelism < 1 {
		fmt.Fprintln(os.Stderr, "parallelism must be at least 1")
		os.Exit(1)
	}
	var sizeProvider usage.SizeProvider
	if usageType != "" {
		switch usageType {
		case "logical":
			sizeProvider = new(usage.LogicalUsage)
		case "physical":
			sizeProvider = new(usage.PhysicalUsage)
		default:
			fmt.Fprintln(os.Stderr, "usageType only support `logical`, `physical`")
			os.Exit(1)
		}
	}

	rootFile, err := os.Stat(rootPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, locales.GetMsg(constants.MAIN_INPUT_PATH_ERROR_KEY), err)
		os.Exit(1)
	}
	if !rootFile.IsDir() {
		fmt.Fprintln(os.Stderr, locales.GetMsg(constants.MAIN_INPUT_PATH_NOT_DIR_KEY))
		os.Exit(1)
	}

	outPutFile, err := os.Stat(outputPath)
	if err == nil {
		if outPutFile.IsDir() {
			outputPath = outputPath + system.FileSeparator + "scan.txt"
		}
		delExistsFile(outputPath)
	}

	sacnOutFile, err := os.OpenFile(outputPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Println(locales.GetMsg(constants.MAIN_OPEN_SCAN_FILE_FAIL_KEY))
		return
	}
	defer sacnOutFile.Close()
	sc := scan.NewScanner(thresholdByte, sacnOutFile, sizeProvider)

	fmt.Printf(locales.GetMsg(constants.MAIN_SCAN_INFO_KEY), rootPath, outputPath, thresholdByte)
	system.PrintSysInfo()

	t := time.Now()
	if parallelism == 1 {
		sc.ScanInputPath(rootPath)
	} else {
		ps := scan.NewParallelScanner(parallelism, sc)
		ps.Scan(rootPath)
	}
	cost_time := time.Since(t)
	fmt.Printf("%s%s\n", locales.GetMsg(constants.MAIN_SCAN_TIME_KEY), cost_time)
}

func cleanFile() {
	if outputPath == "" {
		fmt.Fprintln(os.Stderr, locales.GetMsg(constants.MAIN_OUTPUT_FILE_PARAM_EMPTY_KEY))
		os.Exit(1)
	}
	fmt.Printf(locales.GetMsg(constants.MAIN_START_CLEAN_KEY), outputPath)

	var adviceMap map[string]advisor.Advice
	var err error
	if advicePath != "" {
		adviceMap, err = advisor.LoadAdvice(advicePath)
		if err != nil {
			fmt.Printf(locales.GetMsg(constants.MAIN_ADVICE_LOAD_ERROR), advicePath)
			os.Exit(1)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	cl := clean.NewCleaner(outputPath, ctx)
	if adviceMap != nil {
		cl.SetAdviceMap(adviceMap)
	}
	cl.CleanFile()
}

func adviseFile() {
	if outputPath == "" {
		fmt.Println(locales.GetMsg(constants.MAIN_OUTPUT_FILE_PARAM_EMPTY_KEY))
		os.Exit(1)
	}
	targetAdvice := advicePath
	if targetAdvice == "" {
		targetAdvice = "advice.json"
	}

	entries, err := advisor.ParseScanFile(outputPath)
	if err != nil {
		fmt.Printf("Failed to parse scan file %s: %v\n", outputPath, err)
		os.Exit(1)
	}
	if len(entries) == 0 {
		fmt.Println("No pending entries found in scan file.")
		return
	}

	batchSize, _ := getEnvOrDefault("LLM_REQUEST_BATCH", advisor.DefaultBatchSize)
	concurrenySize, _ := getEnvOrDefault("LLM_REQUEST_CONCURRENCY", advisor.DefaultConcurrencySize)
	maxRetry, _ := getEnvOrDefault("LLM_REQUEST_RETRY", advisor.DefaultMaxRetry)

	cfg := advisor.Config{
		BaseURL:         os.Getenv("LLM_BASE_URL"),
		APIKey:          os.Getenv("LLM_API_KEY"),
		Model:           os.Getenv("LLM_MODEL"),
		BatchSize:       batchSize,
		Language:        language,
		ConcurrencySize: concurrenySize,
		MaxRetry:        maxRetry,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	adv := advisor.NewAdvisor(cfg, ctx)
	results, err := adv.Advise(entries)
	if err != nil {
		fmt.Printf("AI advise failed: %v\n", err)
		os.Exit(1)
	}
	if err := advisor.SaveAdvice(targetAdvice, results); err != nil {
		fmt.Printf("Failed to save advice file %s: %v\n", targetAdvice, err)
		os.Exit(1)
	}
	fmt.Printf("Saved %d AI suggestions to %s\n", len(results), targetAdvice)
}

func getEnvOrDefault(envKey string, defaultVal int) (int, error) {
	envVal := os.Getenv(envKey)
	result := defaultVal
	var err error
	if envVal != "" {
		result, err = strconv.Atoi(envVal)
		if err != nil {
			fmt.Printf("Failed to parse %s env %s: %v, use default val %d\n", envKey, envVal, err, defaultVal)
			return defaultVal, err
		}
	}
	return result, nil
}

func main() {
	flag.Parse()
	loadLanguage()

	if len(os.Args) <= 1 {
		fmt.Fprintln(os.Stderr, locales.GetMsg(constants.MAIN_ENTER_PARAMS_KEY))
		flag.PrintDefaults()
		os.Exit(1)
	}

	switch methodType {
	case "scan":
		scanFile()
	case "clean":
		cleanFile()
	case "advisor":
		adviseFile()
	default:
		fmt.Println(locales.GetMsg(constants.MAIN_METHOD_ERROR_KEY))
		os.Exit(1)
	}
}
