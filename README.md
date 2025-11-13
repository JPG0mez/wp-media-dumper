# wp-media-dumper

WordPress media endpoint scanner and downloader. Discovers and downloads media files from WordPress sites via the REST API. Obvi gpt assited ._.

## Installation

```
go build -o wp-media-dumper
or
go install .
```

### Basic scanning

Scan a single WordPress site:
```bash
./wp-media-dumper -u https://example.com
```

Scan multiple sites from a file:
```bash
./wp-media-dumper -l targets.txt
```

### Download media files

Download all discovered media:
```bash
./wp-media-dumper -u https://example.com -d
```

Specify download directory:
```bash
./wp-media-dumper -u https://example.com -d -dir /path/to/downloads
```

### Save results

Save URLs to file:
```bash
./wp-media-dumper -u https://example.com -urls output.txt
```

Save full JSON results:
```bash
./wp-media-dumper -u https://example.com -o results.json
```

## Options

```
-u <url>          Target WordPress URL
-l <file>         File containing list of WordPress URLs
-d                Download all discovered media files
-dir <path>       Directory for downloaded files (default: wp-dumps)
-o <file>         Output file for JSON results
-urls <file>      Save media URLs to file
-t <num>          Number of concurrent threads (default: 2)
-timeout <sec>    HTTP timeout in seconds (default: 30)
-delay <ms>       Delay between requests in milliseconds (default: 1000)
-ft <type>        Filter by file type (pdf, jpg, etc)
-ua <string>      User-Agent string
-proxy <url>      HTTP proxy URL
-k                Skip SSL verification
-q                Quiet mode
-vv               Verbose mode (show errors)
-json             JSON output
-v                Show version
-h                Show help
```

## Examples

Scan site and filter PDFs only:
```bash
./wp-media-dumper -u https://example.com -ft pdf
```

Download with custom threads and delay:
```bash
./wp-media-dumper -u https://example.com -d -t 5 -delay 500
```

Scan multiple sites and save results:
```bash
./wp-media-dumper -l sites.txt -o results.json -urls all-media.txt
```

Use proxy:
```bash
./wp-media-dumper -u https://example.com -proxy http://localhost:8080
```

## How it works

1. Attempts to access WordPress REST API endpoints:
   - `/wp-json/wp/v2/media`
   - `/index.php/wp-json/wp/v2/media`
   - `/?rest_route=/wp/v2/media`

2. Enumerates all media items using pagination

3. Extracts metadata (ID, title, URL, type, dimensions, etc.)

When scanning multiple sites, each site gets its own subdirectory.
