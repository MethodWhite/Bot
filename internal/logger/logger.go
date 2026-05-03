package logger

import (
	"fmt"
	"time"
)

type Level string

const (
	DEBUG Level = "DEBUG"
	INFO  Level = "INFO"
	WARN  Level = "WARN"
	ERROR Level = "ERROR"
	REQ   Level = "REQ"
	AUTH  Level = "AUTH"
	OK    Level = "OK"
)

func Log(level Level, msg string) {
	fmt.Printf("[%s] [%s] %s\n",
		time.Now().Format("2006-01-02 15:04:05"),
		level, msg,
	)
}

func Debug(msg string) { Log(DEBUG, msg) }
func Info(msg string)  { Log(INFO, msg) }
func Warn(msg string)  { Log(WARN, msg) }
func Error(msg string) { Log(ERROR, msg) }
func Req(msg string)   { Log(REQ, msg) }
func Auth(msg string)  { Log(AUTH, msg) }
func Ok(msg string)    { Log(OK, msg) }

func Debugf(format string, args ...interface{}) { Debug(fmt.Sprintf(format, args...)) }
func Infof(format string, args ...interface{})  { Info(fmt.Sprintf(format, args...)) }
func Warnf(format string, args ...interface{})  { Warn(fmt.Sprintf(format, args...)) }
func Errorf(format string, args ...interface{}) { Error(fmt.Sprintf(format, args...)) }
func Reqf(format string, args ...interface{})   { Req(fmt.Sprintf(format, args...)) }
func Authf(format string, args ...interface{})  { Auth(fmt.Sprintf(format, args...)) }
func Okf(format string, args ...interface{})    { Ok(fmt.Sprintf(format, args...)) }
