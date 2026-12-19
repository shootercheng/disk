package clean

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/shootercheng/disk/v3/pkg/constants"
	"github.com/shootercheng/disk/v3/pkg/locales"
)

type Cleaner struct {
	scanOutputPath string
	ctx            context.Context
}

func NewCleaner(scanOutputPath string, ctx context.Context) *Cleaner {
	return &Cleaner{
		scanOutputPath: scanOutputPath,
		ctx:            ctx,
	}
}

func (c *Cleaner) CleanFile() {
	fileBytes, err := os.ReadFile(c.scanOutputPath)
	if err != nil {
		fmt.Printf(locales.GetMsg(constants.CLEAN_READ_RESULT_FAIL_KEY), c.scanOutputPath, err.Error())
		return
	}
	fileContent := string(fileBytes)
	dataLines := strings.Split(fileContent, "\n")
	indexMap := make(map[int]string)
	c.deleteFIleOrDir(dataLines, indexMap, constants.FILE)
	c.deleteFIleOrDir(dataLines, indexMap, constants.FILE_DIR)
	c.writeDelResult(dataLines, indexMap)
}

func (c *Cleaner) writeDelResult(dataLines []string, indexMap map[int]string) {
	for index, line := range dataLines {
		if value, ok := indexMap[index]; !ok || value != constants.DELETE_OK {
			continue
		}
		dataLines[index] = constants.DELETE_FLAG + line
	}
	result := strings.Join(dataLines, "\n")
	err := os.WriteFile(c.scanOutputPath, []byte(result), 0644)
	if err != nil {
		fmt.Printf(locales.GetMsg(constants.CLEAN_WRITE_DELETE_RESULT_FAIL_KEY), c.scanOutputPath, err.Error())
	}

}

func (c *Cleaner) deleteFIleOrDir(lines []string, indexMap map[int]string, delType string) {
	for index, line := range lines {
		select {
		case <-c.ctx.Done():
			fmt.Println(locales.GetMsg(constants.CLEAN_BREAK_EXIT_KEY))
			c.writeDelResult(lines, indexMap)
			os.Exit(1)
			return
		default:
			if len(line) == 0 {
				continue
			}
			if strings.HasPrefix(line, constants.DELETE_FLAG) {
				continue
			}
			filePrefix := fmt.Sprintf("[%s]:", delType)
			content, found := strings.CutPrefix(line, filePrefix)
			if !found {
				continue
			}
			lastIndex := strings.LastIndex(content, ",")
			if lastIndex == -1 {
				continue
			}
			filePath := content[:lastIndex]
			var userInput string
			fmt.Printf(locales.GetMsg(constants.CLEAN_CONFIRM_DELETE_KEY), delType, filePath)
			fmt.Scanln(&userInput)
			userInput = strings.ToUpper(strings.Trim(userInput, " "))
			switch userInput {
			case "Y":
				_, err := os.Stat(filePath)
				if err != nil {
					if os.IsNotExist(err) {
						indexMap[index] = constants.DELETE_OK
						fmt.Printf(locales.GetMsg(constants.CLEAN_FILE_NOT_EXISTS_KEY), filePath)
					}
					continue
				}
				if delType == constants.FILE_DIR {
					item, err := os.ReadDir(filePath)
					if err != nil {
						continue
					}
					if len(item) > 0 {
						fmt.Println(locales.GetMsg(constants.CLEAN_DIR_NOT_EMPTY_KEY))
						continue
					}
				}
				err = os.Remove(filePath)
				if err != nil {
					fmt.Printf(locales.GetMsg(constants.CLEAN_DELETE_FAIL_KEY), delType, filePath, err.Error())
					indexMap[index] = err.Error()
				} else {
					fmt.Printf(locales.GetMsg(constants.CLEAN_DELETE_SUCCESS_KEY), delType, filePath)
					indexMap[index] = constants.DELETE_OK
				}
			case "N":
			case "Q":
				c.writeDelResult(lines, indexMap)
				os.Exit(0)
			default:
				fmt.Println(locales.GetMsg(constants.CLEAN_UNKNOWN_COMMAND_KEY))
			}
		}
	}
}
