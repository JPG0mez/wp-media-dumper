package main

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/schollz/progressbar/v3"
)

var version = "1.0.0"

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

type MediaItem struct {
	ID       int    `json:"id"`
	Date     string `json:"date"`
	Modified string `json:"modified"`
	Slug     string `json:"slug"`
	Title    struct {
		Rendered string `json:"rendered"`
	} `json:"title"`
	MediaType  string `json:"media_type"`
	MimeType   string `json:"mime_type"`
	SourceURL  string `json:"source_url"`
	MediaDetails struct {
		Width    int    `json:"width"`
		Height   int    `json:"height"`
		File     string `json:"file"`
		FileSize int    `json:"filesize"`
	} `json:"media_details"`
}

type Config struct {
	Target       string
	TargetList   string
	Output       string
	URLList      string
	Dump         bool
	DumpDir      string
	Threads      int
	Timeout      int
	Delay        int
	UserAgent    string
	Proxy        string
	Quiet        bool
	Verbose      bool
	JSON         bool
	SkipSSL      bool
	FilterType   string
}

func main() {
	var config Config

	flag.StringVar(&config.Target, "u", "", "Target WordPress URL")
	flag.StringVar(&config.TargetList, "l", "", "File containing list of WordPress URLs")
	flag.StringVar(&config.Output, "o", "", "Output file for JSON results")
	flag.StringVar(&config.URLList, "urls", "", "Save media URLs to file")
	flag.BoolVar(&config.Dump, "d", false, "Download all discovered media files")
	flag.StringVar(&config.DumpDir, "dir", "wp-dumps", "Directory for downloaded files")
	flag.IntVar(&config.Threads, "t", 2, "Number of concurrent threads")
	flag.IntVar(&config.Timeout, "timeout", 30, "HTTP timeout in seconds")
	flag.IntVar(&config.Delay, "delay", 1000, "Delay between requests in milliseconds")
	flag.StringVar(&config.UserAgent, "ua", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)", "User-Agent")
	flag.StringVar(&config.Proxy, "proxy", "", "HTTP proxy URL")
	flag.BoolVar(&config.Quiet, "q", false, "Quiet mode")
	flag.BoolVar(&config.Verbose, "vv", false, "Verbose mode (show errors)")
	flag.BoolVar(&config.JSON, "json", false, "JSON output")
	flag.BoolVar(&config.SkipSSL, "k", false, "Skip SSL verification")
	flag.StringVar(&config.FilterType, "ft", "", "Filter by file type (pdf, jpg, etc)")

	showVersion := flag.Bool("v", false, "Show version")
	showHelp := flag.Bool("h", false, "Show help")
	flag.Parse()

	if *showVersion {
		fmt.Printf("wp-media-dumper v%s\n", version)
		os.Exit(0)
	}

	if *showHelp || (config.Target == "" && config.TargetList == "") {
		fmt.Printf("wp-media-dumper v%s - WordPress Media Endpoint Scanner\n\n", version)
		fmt.Println("Usage:")
		fmt.Println("  wp-media-dumper -u <url>           Scan single site")
		fmt.Println("  wp-media-dumper -l <file>          Scan multiple sites from file")
		fmt.Println("  wp-media-dumper -u <url> -d        Download all files")
		fmt.Println("\nOptions:")
		flag.PrintDefaults()
		os.Exit(0)
	}

	// Process targets
	var targets []string

	if config.TargetList != "" {
		file, err := os.Open(config.TargetList)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading target list: %v\n", err)
			os.Exit(1)
		}
		defer file.Close()

		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line != "" && !strings.HasPrefix(line, "#") {
				targets = append(targets, normalizeURL(line))
			}
		}
	} else if config.Target != "" {
		targets = []string{normalizeURL(config.Target)}
	}

	if len(targets) == 0 {
		fmt.Fprintf(os.Stderr, "Error: No valid targets found\n")
		os.Exit(1)
	}

	client := createHTTPClient(config)

	// Process each target
	for _, target := range targets {
		if !config.Quiet && !config.JSON {
			if len(targets) > 1 {
				fmt.Printf("\n[%s]\n", target)
			} else {
				fmt.Printf("Target: %s\n", target)
			}
		}

		processTarget(client, target, config)
	}
}

func normalizeURL(target string) string {
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		target = "https://" + target
	}
	return strings.TrimSuffix(target, "/")
}

func sanitizeDirName(urlStr string) string {
	u, err := url.Parse(urlStr)
	if err != nil {
		return strings.ReplaceAll(urlStr, "/", "_")
	}
	return strings.ReplaceAll(u.Host, ":", "_")
}

func processTarget(client *http.Client, target string, config Config) {
	accessible, totalItems := checkEndpoint(client, target, config)

	if !accessible {
		if !config.Quiet {
			fmt.Fprintf(os.Stderr, "Error: %s - WordPress media endpoint not accessible\n", target)
		}
		return
	}

	if !config.Quiet && !config.JSON {
		fmt.Printf("Found %d media items\n", totalItems)
	}

	mediaItems := enumerateAllMedia(client, target, totalItems, config)

	if len(mediaItems) == 0 {
		if !config.Quiet {
			fmt.Printf("No media items found\n")
		}
		return
	}

	// Default action: print URLs
	if !config.JSON && !config.Quiet && !config.Dump && config.URLList == "" && config.Output == "" {
		for _, item := range mediaItems {
			fmt.Println(item.SourceURL)
		}
	}

	// Save JSON results
	if config.Output != "" {
		saveResults(mediaItems, config.Output, target)
		if !config.Quiet {
			fmt.Printf("JSON saved to: %s\n", config.Output)
		}
	}

	// Save URL list
	if config.URLList != "" {
		saveURLList(mediaItems, config.URLList, target)
		if !config.Quiet {
			fmt.Printf("URLs saved to: %s\n", config.URLList)
		}
	}

	// Download files
	if config.Dump {
		// Create nested folder structure for multiple targets
		dumpDir := config.DumpDir
		if config.TargetList != "" {
			dumpDir = filepath.Join(config.DumpDir, sanitizeDirName(target))
		}

		if !config.Quiet {
			fmt.Printf("Downloading %d files to %s\n", len(mediaItems), dumpDir)
		}
		downloadFiles(client, mediaItems, dumpDir, config)
	}

	// JSON output
	if config.JSON {
		output := map[string]interface{}{
			"target": target,
			"count":  len(mediaItems),
			"items":  mediaItems,
		}
		jsonOutput, _ := json.MarshalIndent(output, "", "  ")
		fmt.Println(string(jsonOutput))
	}
}

func createHTTPClient(config Config) *http.Client {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: config.SkipSSL,
		},
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 100,
	}

	if config.Proxy != "" {
		proxyURL, err := url.Parse(config.Proxy)
		if err == nil {
			transport.Proxy = http.ProxyURL(proxyURL)
		}
	}

	return &http.Client{
		Transport: transport,
		Timeout:   time.Duration(config.Timeout) * time.Second,
	}
}

func checkEndpoint(client *http.Client, target string, config Config) (bool, int) {
	endpoints := []string{
		"/wp-json/wp/v2/media",
		"/index.php/wp-json/wp/v2/media",
		"/?rest_route=/wp/v2/media",
	}

	for _, endpoint := range endpoints {
		url := target + endpoint + "?per_page=1"

		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			continue
		}

		req.Header.Set("User-Agent", config.UserAgent)
		req.Header.Set("Accept", "application/json")

		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		defer resp.Body.Close()

		if resp.StatusCode == 200 {
			totalItems := 0
			if totalHeader := resp.Header.Get("X-WP-Total"); totalHeader != "" {
				totalItems, _ = strconv.Atoi(totalHeader)
			}

			body, _ := io.ReadAll(resp.Body)
			if strings.Contains(string(body), "source_url") {
				return true, totalItems
			}
		}
	}

	return false, 0
}

func enumerateAllMedia(client *http.Client, target string, totalItems int, config Config) []MediaItem {
	var allItems []MediaItem
	perPage := 100
	totalPages := (totalItems + perPage - 1) / perPage

	if totalPages == 0 {
		totalPages = 1
	}

	var bar *progressbar.ProgressBar
	if !config.JSON && !config.Quiet {
		bar = progressbar.NewOptions(totalPages,
			progressbar.OptionSetDescription("Fetching"),
			progressbar.OptionSetWidth(30),
			progressbar.OptionShowCount(),
		)
	}

	for page := 1; page <= totalPages; page++ {
		// Add configurable delay between requests to avoid rate limiting
		if page > 1 && config.Delay > 0 {
			time.Sleep(time.Duration(config.Delay) * time.Millisecond)
		}

		url := fmt.Sprintf("%s/wp-json/wp/v2/media?per_page=%d&page=%d", target, perPage, page)

		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			continue
		}

		req.Header.Set("User-Agent", config.UserAgent)
		req.Header.Set("Accept", "application/json")

		// Retry logic for failed requests
		var resp *http.Response
		var lastErr error
		for retries := 0; retries < 3; retries++ {
			resp, err = client.Do(req)
			if err == nil && resp != nil && resp.StatusCode != 429 && resp.StatusCode != 503 {
				break
			}
			lastErr = err
			if resp != nil {
				if config.Verbose {
					fmt.Printf("Page %d: Got status %d, retrying...\n", page, resp.StatusCode)
				}
				if resp.StatusCode == 429 || resp.StatusCode == 503 {
					resp.Body.Close()
					time.Sleep(time.Duration(3+retries) * time.Second)
					continue
				}
			}
			if retries < 2 {
				if config.Verbose && err != nil {
					fmt.Printf("Page %d: Request failed: %v, retrying...\n", page, err)
				}
				time.Sleep(2 * time.Second)
			}
		}

		if err != nil || resp == nil {
			if config.Verbose {
				fmt.Printf("Page %d: Failed after retries: %v\n", page, lastErr)
			}
			continue
		}

		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != 200 {
			if config.Verbose {
				fmt.Printf("Page %d: Non-200 status code: %d\n", page, resp.StatusCode)
			}
			continue
		}

		var items []MediaItem
		if err := json.Unmarshal(body, &items); err != nil {
			if config.Verbose {
				fmt.Printf("Page %d: Failed to parse JSON: %v\n", page, err)
				fmt.Printf("Response body: %s\n", string(body[:min(500, len(body))]))
			}
			continue
		}

		for _, item := range items {
			if shouldIncludeItem(item, config) {
				allItems = append(allItems, item)
			}
		}

		if bar != nil {
			bar.Add(1)
		}

		// Don't break early - WordPress can return fewer items on some pages
		// We should process all calculated pages
	}

	if bar != nil {
		fmt.Println()
	}

	return allItems
}

func shouldIncludeItem(item MediaItem, config Config) bool {
	if config.FilterType != "" {
		ext := strings.ToLower(filepath.Ext(item.SourceURL))
		filterExt := strings.ToLower(config.FilterType)
		if !strings.HasPrefix(filterExt, ".") {
			filterExt = "." + filterExt
		}
		if ext != filterExt {
			return false
		}
	}
	return true
}

func downloadFiles(client *http.Client, items []MediaItem, dumpDir string, config Config) {
	if err := os.MkdirAll(dumpDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating directory: %v\n", err)
		return
	}

	var wg sync.WaitGroup
	semaphore := make(chan struct{}, config.Threads)

	var bar *progressbar.ProgressBar
	if !config.Quiet {
		bar = progressbar.NewOptions(len(items),
			progressbar.OptionSetDescription("Downloading"),
			progressbar.OptionSetWidth(30),
			progressbar.OptionShowCount(),
		)
	}

	successCount := 0
	failCount := 0
	var mu sync.Mutex

	for _, item := range items {
		wg.Add(1)
		semaphore <- struct{}{}

		go func(item MediaItem) {
			defer wg.Done()
			defer func() { <-semaphore }()

			success := downloadFile(client, item, dumpDir, config)

			mu.Lock()
			if success {
				successCount++
			} else {
				failCount++
			}
			if bar != nil {
				bar.Add(1)
			}
			mu.Unlock()
		}(item)
	}

	wg.Wait()

	if !config.Quiet {
		fmt.Println()
		fmt.Printf("Downloaded: %d successful, %d failed\n", successCount, failCount)
	}
}

func downloadFile(client *http.Client, item MediaItem, dumpDir string, config Config) bool {
	req, err := http.NewRequest("GET", item.SourceURL, nil)
	if err != nil {
		return false
	}

	req.Header.Set("User-Agent", config.UserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return false
	}

	filename := path.Base(item.SourceURL)
	if filename == "" || filename == "." {
		filename = fmt.Sprintf("file_%d", item.ID)
	}

	// Organize by file type
	ext := strings.TrimPrefix(filepath.Ext(filename), ".")
	if ext == "" {
		ext = "misc"
	}

	dirPath := filepath.Join(dumpDir, ext)
	os.MkdirAll(dirPath, 0755)

	filePath := filepath.Join(dirPath, filename)

	file, err := os.Create(filePath)
	if err != nil {
		return false
	}
	defer file.Close()

	_, err = io.Copy(file, resp.Body)
	return err == nil
}

func saveResults(items []MediaItem, outputFile string, target string) {
	// If processing multiple targets, append to file
	var existingData []map[string]interface{}

	if _, err := os.Stat(outputFile); err == nil {
		data, _ := os.ReadFile(outputFile)
		json.Unmarshal(data, &existingData)
	}

	result := map[string]interface{}{
		"target": target,
		"count":  len(items),
		"items":  items,
		"date":   time.Now().Format(time.RFC3339),
	}

	existingData = append(existingData, result)

	data, err := json.MarshalIndent(existingData, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Failed to marshal results: %v\n", err)
		return
	}

	if err := os.WriteFile(outputFile, data, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "Error: Failed to save results: %v\n", err)
	}
}

func saveURLList(items []MediaItem, outputFile string, target string) {
	file, err := os.OpenFile(outputFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Failed to open URL file: %v\n", err)
		return
	}
	defer file.Close()

	// Add comment header for target if multiple
	if target != "" {
		fmt.Fprintf(file, "\n# %s\n", target)
	}

	for _, item := range items {
		fmt.Fprintln(file, item.SourceURL)
	}
}