package agent

import (
	"regexp"
	"strings"
)

// Risk levels, lowest to highest.
const (
	RiskRead        = "read"
	RiskChange      = "change"
	RiskDestructive = "destructive"
)

var rank = map[string]int{RiskRead: 0, RiskChange: 1, RiskDestructive: 2}

var (
	destructiveRe = regexp.MustCompile(`(?i)(\bdelete\b|\bdrain\b|kubeadm\s+reset|(^|[;&|]\s*|sudo\s+)rm\s|(^|[;&|]\s*)rmdir\b|\bremove-item\b|--force\b|--grace-period=0|\bscale\b.*--replicas[= ]0\b|\btruncate\b|\bmkfs|\bdd\s|\bcordon\b|\bhelm\s+uninstall\b|kind\s+delete|\bshutdown\b|\breboot\b|>\s*/etc/)`)
	dryRunRe      = regexp.MustCompile(`^\s*kubectl\s+(apply|create|replace|patch|delete)\b.*--dry-run(=server|=client)?\b`)
	readRe        = regexp.MustCompile(`(?i)^\s*(kubectl\s+(get|describe|logs|top|explain|api-resources|api-versions|version|cluster-info|config\s+(view|get-contexts|current-context)|auth\s+can-i|diff)|kubeadm\s+(version|config\s+print|certs\s+check-expiration|token\s+list)|helm\s+(list|ls|status|get|show|search|version|template)|kind\s+(get|version)|cat|ls|echo|which|uname|systemctl\s+status|journalctl|free|df|ip\s+a|hostname)\b`)
)

// filterRe: commands that only transform text on stdin (no -i, no files written).
var filterRe = regexp.MustCompile(`^\s*(grep|egrep|fgrep|wc|head|tail|sort|uniq|cut|jq|column|tr|nl)(\s+[^-\s][^\s]*|\s+-[\w-]+(=\S+)?|\s+'[^']*'|\s+"[^"]*")*\s*$`)

// readPipeline: a read command piped only through text filters, e.g.
// "kubectl get nodes | grep -c Ready". Nothing in it can change anything.
func readPipeline(command string) bool {
	if strings.ContainsAny(command, ";&>`$") || strings.Contains(command, "||") || !strings.Contains(command, "|") {
		return false
	}
	parts := strings.Split(command, "|")
	if !readRe.MatchString(parts[0]) {
		return false
	}
	for _, p := range parts[1:] {
		if !filterRe.MatchString(p) {
			return false
		}
	}
	return true
}

// Classify takes the higher of the model's claimed risk and kube's own reading of the command.
// The model can raise a command's risk but never lower it below what kube detects.
func Classify(command, claimed string) string {
	detected := RiskChange
	if destructiveRe.MatchString(command) {
		detected = RiskDestructive
	} else if !strings.ContainsAny(command, ";&|>`$") && (readRe.MatchString(command) || dryRunRe.MatchString(command)) {
		detected = RiskRead
	} else if readPipeline(command) {
		detected = RiskRead
	}
	if c, ok := rank[claimed]; ok && c > rank[detected] {
		return claimed
	}
	return detected
}

var secretRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(token|password|passwd|secret|api[_-]?key|client-key-data|client-certificate-data|certificate-authority-data)(["']?\s*[:=]\s*["']?)[^\s"',]+`),
	regexp.MustCompile(`(?i)(--token|--password|--certificate-key)(\s+|=)\S+`),
	regexp.MustCompile(`\b[a-z0-9]{6}\.[a-z0-9]{16}\b`),                                 // kubeadm bootstrap token
	regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`), // JWTs
	regexp.MustCompile(`sk-[A-Za-z0-9_-]{16,}`),
}

// Redact removes credentials from text before it is sent to a remote model.
func Redact(s string) string {
	for i, re := range secretRes {
		if i < 2 {
			s = re.ReplaceAllString(s, "${1}${2}[REDACTED]")
		} else {
			s = re.ReplaceAllString(s, "[REDACTED]")
		}
	}
	return s
}
