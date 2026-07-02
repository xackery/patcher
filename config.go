package main

import "strings"

var (
	buildVersion   = "dev"
	serverName     = "Patcher"
	fileName       = "patcher"
	fileListURL    = "https://example.com/patches/"
	patcherURL     = ""
	storageURL     = ""
	manifestSuffix = "rof"
)

func buildConfig() Config {
	return Config{
		Version:        cleanDefault(buildVersion, "dev"),
		ServerName:     cleanDefault(serverName, "Patcher"),
		FileName:       cleanDefault(fileName, "patcher"),
		FileListURL:    ensureTrailingSlash(cleanDefault(fileListURL, "https://example.com/patches/")),
		PatcherURL:     ensureOptionalTrailingSlash(patcherURL),
		StorageURL:     ensureOptionalTrailingSlash(storageURL),
		ManifestSuffix: cleanDefault(manifestSuffix, "rof"),
	}
}

func cleanDefault(value string, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func ensureOptionalTrailingSlash(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	return ensureTrailingSlash(value)
}
