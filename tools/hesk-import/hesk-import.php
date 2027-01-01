<?php
/*
 * hesk-import.php - copy tickets from HESK into Go Help Desk through its REST API.
 *
 * One file. PHP 7.4+. Needs ext mysqli (reads the HESK database), ext curl or
 * allow_url_fopen (calls the API), and ext json. Writes only through the API.
 * Operator guide: README.md. Ambiguities and decisions: NOTES.md.
 */

const IMPORT_VERSION = '1.0.0';
const EX_OK = 0;
const EX_FAILED = 1;
const EX_USAGE = 2;
const EX_REFUSED = 3;
const EX_HESK = 4;
const EX_ABORT = 5;
const EX_BUG = 70;

const CAP_BODY = 50000;
const KEEP_BODY = 49800;
const CAP_SUBJECT = 500;
const CAP_ATT_NAME = 255;
const CAP_GUEST_NAME = 200;
const UUID_RE = '/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i';

const FLAG_OPTS = array(
    'dry-run', 'yes', 'attachments', 'attachments-only', 'open-only', 'subject-prefix',
    'no-history', 'no-remote-check', 'allow-email', 'allow-http', 'offline', 'help', 'version',
);
const VALUE_OPTS = array(
    'hesk-dir', 'db-host', 'db-port', 'db-name', 'db-user', 'db-prefix', 'db-pass-file',
    'attach-dir', 'url', 'api-key-file', 'api-key', 'limit', 'since', 'only', 'state',
    'report', 'map', 'fallback-category', 'fallback-status', 'no-account', 'resolved-as',
    'timezone', 'hesk-charset', 'tag', 'timeout', 'closed-requester', 'offline-reference',
);
const PRIO_BY_HESK = array(0 => 'critical', 1 => 'high', 2 => 'medium', 3 => 'low');
const PRIO_LABEL = array(0 => 'Critical', 1 => 'High', 2 => 'Medium', 3 => 'Low');
const HESK_STATUS_LABEL = array(
    0 => 'New', 1 => 'Waiting reply', 2 => 'Replied', 3 => 'Resolved',
    4 => 'In progress', 5 => 'On hold',
);

/* ------------------------------------------------------------------ errors and output */

$GLOBALS['SECRETS'] = array();

class ImportExit extends Exception
{
    public $exitCode;

    public function __construct($code, $message)
    {
        parent::__construct($message);
        $this->exitCode = $code;
    }
}

function stop($code, $message)
{
    throw new ImportExit($code, $message);
}

function scrub($s)
{
    foreach ($GLOBALS['SECRETS'] as $secret) {
        if (is_string($secret) && $secret !== '') {
            $s = str_replace($secret, '[redacted]', $s);
        }
    }
    return $s;
}

function say($line)
{
    if (empty($GLOBALS['C']['quiet'])) {
        echo scrub($line) . "\n";
    }
}

function warn_msg($line)
{
    fwrite(STDERR, scrub('warning: ' . $line) . "\n");
}

function err_msg($line)
{
    fwrite(STDERR, scrub($line) . "\n");
}

function vlog($line)
{
    if (!empty($GLOBALS['C']['verbose'])) {
        echo scrub($line) . "\n";
    }
}

function jenc($v)
{
    $s = json_encode($v, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
    if ($s === false) {
        stop(EX_BUG, 'internal error: cannot encode JSON (' . json_last_error_msg() . ')');
    }
    return $s;
}

function json_or_null($raw)
{
    if ($raw === '' || $raw === null) {
        return null;
    }
    $j = json_decode($raw, true);
    return $j;
}

function mask_key($k)
{
    return 'GHD_****' . substr($k, -4);
}

/* ------------------------------------------------------------------ command line */

function cli_fail($msg)
{
    stop(EX_USAGE, $msg . "\nRun with --help for usage.");
}

function parse_cli(array $argv)
{
    $o = array('only' => array());
    $n = count($argv);
    for ($i = 1; $i < $n; $i++) {
        $a = $argv[$i];
        if ($a === '-v' || $a === '-q') {
            $o[substr($a, 1)] = true;
            continue;
        }
        if (substr($a, 0, 2) !== '--') {
            cli_fail('unexpected argument: ' . $a);
        }
        $name = substr($a, 2);
        $val = null;
        $eq = strpos($name, '=');
        if ($eq !== false) {
            $val = substr($name, $eq + 1);
            $name = substr($name, 0, $eq);
        }
        if ($name === 'db-pass') {
            cli_fail('--db-pass is not accepted (it would show in ps). Use --db-pass-file or HESK_DB_PASS.');
        }
        if (in_array($name, FLAG_OPTS, true)) {
            if ($val !== null) {
                cli_fail('--' . $name . ' takes no value');
            }
            $o[$name] = true;
        } elseif (in_array($name, VALUE_OPTS, true)) {
            if ($val === null) {
                if ($i + 1 >= $n) {
                    cli_fail('--' . $name . ' needs a value');
                }
                $val = $argv[++$i];
            }
            if ($name === 'only') {
                $o['only'][] = $val;
            } else {
                $o[$name] = $val;
            }
        } else {
            cli_fail('unknown option --' . $name);
        }
    }
    return $o;
}

function help_text()
{
    return <<<'TXT'
hesk-import.php - copy tickets from HESK into Go Help Desk through its REST API

Usage: php hesk-import.php --hesk-dir DIR --url URL [--dry-run | --yes] [options]
  Secrets: GHD_API_KEY or --api-key-file; HESK_DB_PASS or --db-pass-file.

Modes:  --dry-run            read and check everything, write nothing, write a report
        (default)            import tickets, replies and notes (needs --yes)
        --attachments        also upload attachments in this run
        --attachments-only   upload missing attachments of tickets already imported
Select: --since DATE  --open-only  --only TRACKID  --limit N
Map:    --map FILE (dry run writes it)  --fallback-category PATH|UUID
        --fallback-status NAME|UUID  --no-account guest|self
        --resolved-as closed|resolved  --timezone TZ  --hesk-charset CS
Requester: --closed-requester importer|guest
HESK:   --db-host --db-port --db-name --db-user --db-prefix --attach-dir
Files:  --state FILE (resume and de-duplicate)  --report FILE
Other:  --tag NAME  --subject-prefix  --no-history  --no-remote-check  --allow-email
        --allow-http  --timeout S  -v  -q  --version  --help
Exit:   0 ok, 1 some failed, 2 usage, 3 refused, 4 HESK read error, 5 aborted
Re-running with the same --state never creates a ticket twice.
TXT;
}

function opt_env(array $o, $key, $env)
{
    if (isset($o[$key]) && $o[$key] !== '') {
        return $o[$key];
    }
    $v = getenv($env);
    return ($v !== false && $v !== '') ? $v : null;
}

function positive_int($v, $name)
{
    if (!preg_match('/^[0-9]+$/', (string)$v) || (int)$v < 1) {
        cli_fail($name . ' must be a positive whole number');
    }
    return (int)$v;
}

function normalize_url($u)
{
    $p = parse_url($u);
    if (!is_array($p) || empty($p['scheme']) || empty($p['host'])) {
        return null;
    }
    $scheme = strtolower($p['scheme']);
    if ($scheme !== 'http' && $scheme !== 'https') {
        return null;
    }
    $host = strtolower($p['host']);
    $port = isset($p['port']) ? ':' . $p['port'] : '';
    $path = isset($p['path']) ? rtrim($p['path'], '/') : '';
    return $scheme . '://' . $host . $port . $path;
}

function load_hesk_settings($file)
{
    if (!defined('IN_SCRIPT')) {
        define('IN_SCRIPT', 1);
    }
    $hesk_settings = array();
    include $file;
    return $hesk_settings;
}

function build_config(array $o)
{
    $c = array();
    $c['quiet'] = !empty($o['q']);
    $c['verbose'] = !empty($o['v']);
    $c['dry'] = !empty($o['dry-run']);
    $c['yes'] = !empty($o['yes']);
    $c['offline'] = !empty($o['offline']);
    /* Test hook (hidden from --help): GHD reference data for offline runs. */
    $c['offline_reference'] = isset($o['offline-reference']) ? $o['offline-reference'] : null;
    $c['attachments_only'] = !empty($o['attachments-only']);
    $c['attachments'] = !empty($o['attachments']) || $c['attachments_only'];
    $c['open_only'] = !empty($o['open-only']);
    $c['subject_prefix'] = !empty($o['subject-prefix']);
    $c['no_history'] = !empty($o['no-history']);
    $c['no_remote'] = !empty($o['no-remote-check']);
    $c['allow_email'] = !empty($o['allow-email']);
    $c['allow_http'] = !empty($o['allow-http']);
    $c['mode'] = $c['attachments_only'] ? 'attachments-only' : ($c['dry'] ? 'dry-run' : 'real');
    if ($c['dry']) {
        $c['mode'] = $c['attachments_only'] ? 'attachments-only' : 'dry-run';
    }

    $c['only'] = array();
    foreach ($o['only'] as $tid) {
        if (!preg_match('/^[A-Za-z0-9-]{1,20}$/', $tid)) {
            cli_fail('--only needs a HESK tracking id, got: ' . $tid);
        }
        $c['only'][] = strtoupper($tid);
    }

    $c['limit'] = isset($o['limit']) ? positive_int($o['limit'], '--limit') : 0;
    $c['timeout'] = isset($o['timeout']) ? positive_int($o['timeout'], '--timeout') : 60;

    $c['since'] = '1000-01-01 00:00:00';
    if (isset($o['since'])) {
        if (!preg_match('/^(\d{4}-\d{2}-\d{2})( \d{2}:\d{2}:\d{2})?$/', $o['since'], $m)) {
            cli_fail('--since must be YYYY-MM-DD or YYYY-MM-DD HH:MM:SS');
        }
        $c['since'] = $m[1] . (isset($m[2]) && $m[2] !== '' ? $m[2] : ' 00:00:00');
    }

    $c['no_account'] = isset($o['no-account']) ? $o['no-account'] : 'guest';
    if ($c['no_account'] !== 'guest' && $c['no_account'] !== 'self') {
        cli_fail('--no-account must be guest or self');
    }
    $c['resolved_as'] = isset($o['resolved-as']) ? $o['resolved-as'] : 'closed';
    if ($c['resolved_as'] !== 'closed' && $c['resolved_as'] !== 'resolved') {
        cli_fail('--resolved-as must be closed or resolved');
    }
    $c['closed_requester'] = isset($o['closed-requester']) ? $o['closed-requester'] : 'importer';
    if ($c['closed_requester'] !== 'importer' && $c['closed_requester'] !== 'guest') {
        cli_fail('--closed-requester must be importer or guest');
    }
    $c['tag'] = isset($o['tag']) ? $o['tag'] : 'hesk-import';
    $c['fb_cat'] = isset($o['fallback-category']) ? $o['fallback-category'] : null;
    $c['fb_status'] = isset($o['fallback-status']) ? $o['fallback-status'] : null;
    $c['charset'] = isset($o['hesk-charset']) ? $o['hesk-charset'] : 'windows-1252';
    $c['state'] = isset($o['state']) ? $o['state'] : './hesk-import-state.jsonl';
    $c['map'] = isset($o['map']) ? $o['map'] : './hesk-map.json';
    $c['report'] = isset($o['report']) ? $o['report'] : './hesk-import-report-' . date('Ymd-His') . '.json';

    /* HESK settings file, then overrides: flag, then env, then file. */
    $hdir = opt_env($o, 'hesk-dir', 'HESK_DIR');
    $S = array();
    if ($hdir !== null) {
        $file = rtrim($hdir, '/') . '/hesk_settings.inc.php';
        if (!is_readable($file)) {
            stop(EX_HESK, 'cannot read HESK settings file: ' . $file);
        }
        $S = load_hesk_settings($file);
    }
    $c['hesk_dir'] = $hdir;
    $c['hesk_version'] = isset($S['hesk_version']) ? (string)$S['hesk_version'] : null;
    $c['hesk_language'] = isset($S['language']) && $S['language'] !== '' ? (string)$S['language'] : 'English';
    $c['hesk_settings'] = $S;

    $dbHost = opt_env($o, 'db-host', 'HESK_DB_HOST');
    if ($dbHost === null && isset($S['db_host'])) {
        $dbHost = (string)$S['db_host'];
    }
    $dbPort = opt_env($o, 'db-port', 'HESK_DB_PORT');
    $socket = null;
    if ($dbHost !== null) {
        if (preg_match('/^(.*):(\d+)$/', $dbHost, $m)) {
            $dbHost = $m[1];
            if ($dbPort === null) {
                $dbPort = $m[2];
            }
        } elseif (($p = strpos($dbHost, ':/')) !== false) {
            $socket = substr($dbHost, $p + 1);
            $dbHost = substr($dbHost, 0, $p);
        }
    }
    $c['db_host'] = $dbHost;
    $c['db_port'] = $dbPort !== null ? (int)$dbPort : 3306;
    $c['db_socket'] = $socket;
    $c['db_name'] = opt_env($o, 'db-name', 'HESK_DB_NAME');
    if ($c['db_name'] === null && isset($S['db_name'])) {
        $c['db_name'] = (string)$S['db_name'];
    }
    $c['db_user'] = opt_env($o, 'db-user', 'HESK_DB_USER');
    if ($c['db_user'] === null && isset($S['db_user'])) {
        $c['db_user'] = (string)$S['db_user'];
    }
    $pfix = opt_env($o, 'db-prefix', 'HESK_DB_PREFIX');
    if ($pfix === null) {
        $pfix = isset($S['db_pfix']) ? (string)$S['db_pfix'] : '';
    }
    if (!preg_match('/^[A-Za-z0-9_]*$/', $pfix)) {
        cli_fail('the HESK table prefix may only contain letters, digits and underscores');
    }
    $c['pfix'] = $pfix;

    $pass = null;
    if (isset($o['db-pass-file'])) {
        if (!is_readable($o['db-pass-file'])) {
            stop(EX_USAGE, 'cannot read --db-pass-file');
        }
        $pass = rtrim((string)file_get_contents($o['db-pass-file']), "\r\n");
    } else {
        $env = getenv('HESK_DB_PASS');
        if ($env !== false && $env !== '') {
            $pass = $env;
        } elseif (isset($S['db_pass'])) {
            $pass = (string)$S['db_pass'];
        }
    }
    $c['db_pass'] = $pass !== null ? $pass : '';

    if ($c['db_host'] === null || $c['db_name'] === null || $c['db_user'] === null) {
        cli_fail('no HESK database settings: give --hesk-dir, or --db-host, --db-name and --db-user');
    }

    $attachDir = isset($o['attach-dir']) ? $o['attach-dir'] : (isset($S['attach_dir']) ? (string)$S['attach_dir'] : 'attachments');
    if ($attachDir !== '' && $attachDir[0] !== '/' && $hdir !== null) {
        $attachDir = rtrim($hdir, '/') . '/' . $attachDir;
    }
    $c['attach_dir'] = rtrim($attachDir, '/');

    /* GHD target. */
    $url = opt_env($o, 'url', 'GHD_URL');
    if ($url === null) {
        cli_fail('--url is required (or GHD_URL)');
    }
    $base = normalize_url($url);
    if ($base === null) {
        cli_fail('--url must be an http or https URL with a host');
    }
    $host = parse_url($base, PHP_URL_HOST);
    $isLocal = ($host === 'localhost' || $host === '127.0.0.1' || strpos($host, '.') === false);
    if (substr($base, 0, 5) === 'http:' && !$isLocal && !$c['allow_http']) {
        cli_fail('refusing plain http for ' . $host . ' (use https, or --allow-http)');
    }
    $c['url'] = $base;
    $c['target'] = $base;
    $c['api_base'] = $base . '/api/v1';
    $c['idprefix'] = substr(sha1($base . '|' . $c['db_name'] . '|' . $c['pfix']), 0, 12);

    /* API key: --api-key-file, then GHD_API_KEY. The plain flag only exists to warn. */
    $key = null;
    if (isset($o['api-key'])) {
        warn_msg('--api-key puts the key in the process list. Use GHD_API_KEY or --api-key-file.');
        $key = $o['api-key'];
    } elseif (isset($o['api-key-file'])) {
        if (!is_readable($o['api-key-file'])) {
            stop(EX_USAGE, 'cannot read --api-key-file');
        }
        $perm = fileperms($o['api-key-file']);
        if ($perm !== false && ($perm & 0077) !== 0) {
            warn_msg('the API key file is readable by other users; use mode 600');
        }
        $key = trim((string)file_get_contents($o['api-key-file']));
    } else {
        $env = getenv('GHD_API_KEY');
        if ($env !== false && $env !== '') {
            $key = $env;
        }
    }
    if ($key !== null && $key !== '' && substr($key, 0, 4) !== 'GHD_') {
        cli_fail('the API key does not look like a Go Help Desk key (it starts with GHD_)');
    }
    $c['key'] = ($key !== null && $key !== '') ? $key : null;
    if ($c['key'] !== null) {
        $GLOBALS['SECRETS'][] = $c['key'];
    }
    if (strlen($c['db_pass']) >= 4) {
        $GLOBALS['SECRETS'][] = $c['db_pass'];
    }
    $c['key_label'] = $c['key'] !== null ? mask_key($c['key']) : '(none)';
    if ($c['key'] === null && !$c['offline']) {
        cli_fail('no API key: set GHD_API_KEY or --api-key-file');
    }

    $tz = isset($o['timezone']) ? $o['timezone'] : (isset($S['timezone']) ? (string)$S['timezone'] : date_default_timezone_get());
    if (!in_array($tz, timezone_identifiers_list(), true)) {
        cli_fail('unknown timezone: ' . $tz);
    }
    date_default_timezone_set($tz);
    $c['tz'] = $tz;

    if ($c['attachments'] && !is_dir($c['attach_dir'])) {
        stop(EX_HESK, 'attachment directory does not exist: ' . $c['attach_dir']);
    }
    return $c;
}

/* ------------------------------------------------------------------ text conversion */

function clean_text($s)
{
    if ($s === null) {
        return '';
    }
    $s = str_replace("\0", '', (string)$s);
    if (!preg_match('//u', $s)) {
        $s = charset_to_utf8($s);
    }
    return $s;
}

function charset_to_utf8($s)
{
    $cs = $GLOBALS['C']['charset'];
    if (function_exists('iconv')) {
        $out = @iconv($cs, 'UTF-8//IGNORE', $s);
        if ($out !== false) {
            return $out;
        }
    }
    /* Built-in fallback: each byte is taken as one ISO-8859-1 character. */
    return preg_replace_callback('/[\x80-\xff]/', function ($m) {
        $b = ord($m[0]);
        return chr(0xC0 | ($b >> 6)) . chr(0x80 | ($b & 0x3F));
    }, $s);
}

function html_to_text($s)
{
    $s = str_replace("\r\n", "\n", $s);
    $s = preg_replace('#<br\s*/?>#i', "\n", $s);
    $s = preg_replace('#</(p|div|li|tr)\s*>#i', "\n", $s);
    $s = preg_replace('#<hr\s*/?>#i', "\n", $s);
    $s = preg_replace('#<li(\s[^>]*)?>#i', '- ', $s);
    $s = preg_replace_callback(
        '#<a\s[^>]*?href\s*=\s*(["\'])(.*?)\1[^>]*>(.*?)</a\s*>#is',
        function ($m) {
            $href = $m[2];
            $text = trim(strip_tags($m[3]));
            $plainHref = html_entity_decode($href, ENT_QUOTES | ENT_HTML5, 'UTF-8');
            $plainText = html_entity_decode($text, ENT_QUOTES | ENT_HTML5, 'UTF-8');
            if ($plainText === '' || $plainText === $plainHref) {
                return $href;
            }
            return $text . ' (' . $href . ')';
        },
        $s
    );
    $s = strip_tags($s);
    $s = html_entity_decode($s, ENT_QUOTES | ENT_HTML5, 'UTF-8');
    $s = preg_replace('/\n{3,}/', "\n\n", $s);
    $lines = explode("\n", $s);
    foreach ($lines as $i => $line) {
        $lines[$i] = rtrim($line);
    }
    return rtrim(implode("\n", $lines));
}

function cut_utf8($s, $max)
{
    if (strlen($s) <= $max) {
        return $s;
    }
    $c = substr($s, 0, $max);
    while ($c !== '' && !preg_match('//u', $c)) {
        $c = substr($c, 0, -1);
    }
    return $c;
}

/* Subject: at most 500 bytes. Returns array(text, truncated). */
function fit_subject($s)
{
    if (strlen($s) <= CAP_SUBJECT) {
        return array($s, false);
    }
    return array(cut_utf8($s, 497) . '...', true);
}

/* Body: header prefix plus text, at most 50,000 bytes. Returns array(body, omitted_bytes). */
function fit_body($prefix, $text)
{
    $full = $prefix . $text;
    if (strlen($full) <= CAP_BODY) {
        return array($full, 0);
    }
    $digits = strlen((string)strlen($full));
    $base = strlen("\n\n[HESK import: message truncated, ") + strlen(" bytes omitted]");
    $budget = KEEP_BODY - strlen($prefix) - ($base + $digits);
    if ($budget < 0) {
        $budget = 0;
    }
    $kept = cut_utf8($text, $budget);
    $omitted = strlen($text) - strlen($kept);
    return array($prefix . $kept . "\n\n[HESK import: message truncated, " . $omitted . " bytes omitted]", $omitted);
}

function safe_att_name($n)
{
    $n = preg_replace('/[\x00-\x1f\x7f]/', '', $n);
    $n = preg_replace('/\xE2\x80[\x8E\x8F\xAA-\xAE]|\xE2\x81[\xA6-\xA9]/', '', $n);
    if (strlen($n) > CAP_ATT_NAME) {
        $dot = strrpos($n, '.');
        if ($dot !== false && $dot > 0 && strlen($n) - $dot <= 32) {
            $ext = substr($n, $dot);
            $stem = substr($n, 0, $dot);
        } else {
            $ext = '';
            $stem = $n;
        }
        $n = cut_utf8($stem, CAP_ATT_NAME - strlen($ext)) . $ext;
    }
    if (trim($n) === '') {
        return 'attachment';
    }
    return $n;
}

function clean_email($a)
{
    $a = trim($a);
    if ($a === '' || preg_match('/[^\x20-\x7e]/', $a)) {
        return null;
    }
    if (!filter_var($a, FILTER_VALIDATE_EMAIL)) {
        return null;
    }
    return strtolower($a);
}

function split_addresses($raw)
{
    $out = array();
    foreach (preg_split('/[,;]/', (string)$raw) as $part) {
        $p = trim($part);
        if ($p !== '') {
            $out[] = $p;
        }
    }
    return $out;
}

/* Header values: one line, no CR or LF. */
function hdr_value($v)
{
    return trim(str_replace(array("\r", "\n"), ' ', (string)$v));
}

function lang_name($raw)
{
    $lang = $GLOBALS['C']['hesk_language'];
    $j = json_decode((string)$raw, true);
    if (is_array($j)) {
        if (isset($j[$lang]) && $j[$lang] !== '') {
            return (string)$j[$lang];
        }
        foreach ($j as $v) {
            return (string)$v;
        }
        return '';
    }
    return (string)$raw;
}

function dt_with_zone($s)
{
    if ($s === null || $s === '' || substr($s, 0, 4) === '0000') {
        return null;
    }
    return $s . ' ' . $GLOBALS['C']['tz'];
}

function is_uuid($s)
{
    return is_string($s) && preg_match(UUID_RE, $s) === 1;
}

/* ------------------------------------------------------------------ database */

function db_connect()
{
    global $DB;
    $C = $GLOBALS['C'];
    mysqli_report(MYSQLI_REPORT_OFF);
    $DB = mysqli_init();
    if ($DB === false) {
        stop(EX_HESK, 'mysqli is not available');
    }
    $ok = @$DB->real_connect($C['db_host'], $C['db_user'], $C['db_pass'], $C['db_name'], $C['db_port'], $C['db_socket']);
    if (!$ok) {
        stop(EX_HESK, 'cannot connect to the HESK database at ' . $C['db_host'] . ': ' . $DB->connect_error);
    }
    if (!@$DB->set_charset('utf8mb4')) {
        @$DB->set_charset('utf8');
    }
}

function db_all($sql, $types, array $args)
{
    global $DB;
    $st = $DB->prepare($sql);
    if ($st === false) {
        stop(EX_HESK, 'HESK query failed: ' . $DB->error);
    }
    if ($types !== '') {
        $refs = array($types);
        foreach ($args as $k => $v) {
            $refs[] = &$args[$k];
        }
        call_user_func_array(array($st, 'bind_param'), $refs);
    }
    if (!$st->execute()) {
        stop(EX_HESK, 'HESK query failed: ' . $st->error);
    }
    $res = $st->get_result();
    if ($res === false) {
        stop(EX_HESK, 'HESK query failed: ' . $st->error);
    }
    $rows = $res->fetch_all(MYSQLI_ASSOC);
    $st->close();
    return $rows;
}

function db_query_raw($sql)
{
    global $DB;
    $res = $DB->query($sql);
    if ($res === false) {
        stop(EX_HESK, 'HESK query failed: ' . $DB->error);
    }
    $rows = $res->fetch_all(MYSQLI_ASSOC);
    $res->free();
    return $rows;
}

function table_exists($name)
{
    $rows = db_all(
        'SELECT COUNT(*) AS n FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?',
        's',
        array($name)
    );
    return !empty($rows) && (int)$rows[0]['n'] > 0;
}

/* Column names of a table, as a set. SHOW COLUMNS cannot take a placeholder for the name. */
function table_cols($table)
{
    $cols = array();
    foreach (db_query_raw('SHOW COLUMNS FROM `' . $table . '`') as $r) {
        $cols[$r['Field']] = true;
    }
    return $cols;
}

/* Select list: real columns as-is, missing ones as NULL so the row shape stays the same. */
function sel_cols(array $cols, array $names)
{
    $out = array();
    foreach ($names as $n) {
        $out[] = isset($cols[$n]) ? '`' . $n . '`' : 'NULL AS `' . $n . '`';
    }
    return implode(', ', $out);
}

function need_cols(array $cols, array $names, $table)
{
    foreach ($names as $n) {
        if (!isset($cols[$n])) {
            stop(EX_HESK, 'HESK table ' . $table . ' has no column ' . $n);
        }
    }
}

/* ------------------------------------------------------------------ HTTP and back-off */

function http_do($method, $url, array $headers, $body, $timeout)
{
    if (function_exists('curl_init')) {
        return http_curl($method, $url, $headers, $body, $timeout);
    }
    return http_stream($method, $url, $headers, $body, $timeout);
}

function http_curl($method, $url, array $headers, $body, $timeout)
{
    $ch = curl_init($url);
    $hdrs = array();
    curl_setopt($ch, CURLOPT_CUSTOMREQUEST, $method);
    curl_setopt($ch, CURLOPT_HTTPHEADER, $headers);
    curl_setopt($ch, CURLOPT_RETURNTRANSFER, true);
    curl_setopt($ch, CURLOPT_TIMEOUT, $timeout);
    curl_setopt($ch, CURLOPT_CONNECTTIMEOUT, min(30, $timeout));
    curl_setopt($ch, CURLOPT_FOLLOWLOCATION, false);
    curl_setopt($ch, CURLOPT_HEADERFUNCTION, function ($handle, $line) use (&$hdrs) {
        $p = strpos($line, ':');
        if ($p !== false) {
            $hdrs[strtolower(trim(substr($line, 0, $p)))] = trim(substr($line, $p + 1));
        }
        return strlen($line);
    });
    if ($body !== null) {
        curl_setopt($ch, CURLOPT_POSTFIELDS, $body);
    }
    $raw = curl_exec($ch);
    if ($raw === false) {
        $e = curl_error($ch);
        curl_close($ch);
        return array('status' => 0, 'headers' => array(), 'raw' => '', 'error' => $e);
    }
    $status = (int)curl_getinfo($ch, CURLINFO_HTTP_CODE);
    curl_close($ch);
    return array('status' => $status, 'headers' => $hdrs, 'raw' => (string)$raw, 'error' => null);
}

function http_stream($method, $url, array $headers, $body, $timeout)
{
    $opts = array('http' => array(
        'method' => $method,
        'header' => implode("\r\n", $headers),
        'timeout' => (float)$timeout,
        'ignore_errors' => true,
        'follow_location' => 0,
    ));
    if ($body !== null) {
        $opts['http']['content'] = $body;
    }
    $ctx = stream_context_create($opts);
    $raw = @file_get_contents($url, false, $ctx);
    $lines = isset($http_response_header) ? $http_response_header : array();
    if ($raw === false) {
        return array('status' => 0, 'headers' => array(), 'raw' => '', 'error' => 'connection failed');
    }
    $status = 0;
    $hdrs = array();
    foreach ($lines as $i => $line) {
        if ($i === 0 && preg_match('#^HTTP/\S+\s+(\d{3})#', $line, $m)) {
            $status = (int)$m[1];
            continue;
        }
        $p = strpos($line, ':');
        if ($p !== false) {
            $hdrs[strtolower(trim(substr($line, 0, $p)))] = trim(substr($line, $p + 1));
        }
    }
    return array('status' => $status, 'headers' => $hdrs, 'raw' => (string)$raw, 'error' => null);
}

function error_message(array $r)
{
    if (isset($r['json']['error']['message'])) {
        return (string)$r['json']['error']['message'];
    }
    if ($r['status'] === 0) {
        return 'no answer from the server (' . (isset($r['error']) ? $r['error'] : 'network') . ')';
    }
    return 'HTTP ' . $r['status'];
}

function error_code(array $r)
{
    if (isset($r['json']['error']['code'])) {
        return (string)$r['json']['error']['code'];
    }
    return '';
}

function retry_seconds(array $h)
{
    $v = isset($h['retry-after']) ? $h['retry-after'] : '';
    if ($v !== '' && ctype_digit($v)) {
        $s = (int)$v;
    } elseif ($v !== '' && ($t = strtotime($v)) !== false) {
        $s = $t - time();
    } else {
        $s = 30;
    }
    return min(3600, max(1, $s));
}

/*
 * The one place that talks to GHD. Method, path, optional JSON body, optional
 * Idempotency-Key, optional file upload (multipart field "file").
 *   401            abort the run (exit 5)
 *   429 and 503    sleep Retry-After (default 30 s, max 3600 s), send the same request again.
 *                  429 has no retry limit. 503 gives up after 10 answers (scanner rule, 5).
 *   500/502/504    and network errors: up to 5 retries after 2, 4, 8, 16, 32 s, same key.
 *   other 4xx      returned to the caller, no retry.
 * In dry-run, any non-GET is a programming error (exit 70).
 */
function api($method, $path, $json = null, $idem = null, $upload = null, $timeout = 0)
{
    $C = $GLOBALS['C'];
    if ($method !== 'GET' && !empty($C['dry'])) {
        stop(EX_BUG, 'internal error: ' . $method . ' ' . $path . ' attempted in a dry run');
    }
    if (!empty($C['offline'])) {
        stop(EX_BUG, 'internal error: API call ' . $method . ' ' . $path . ' in offline mode');
    }
    $url = $C['api_base'] . $path;
    $headers = array('Accept: application/json', 'User-Agent: hesk-import/' . IMPORT_VERSION);
    if ($C['key'] !== null) {
        $headers[] = 'Authorization: ApiKey ' . $C['key'];
    }
    $body = null;
    if ($json !== null) {
        $body = jenc($json);
        $headers[] = 'Content-Type: application/json';
    }
    if ($upload !== null) {
        if (function_exists('curl_init')) {
            $body = array('file' => new CURLFile($upload['path'], 'application/octet-stream', $upload['name']));
        } else {
            $boundary = 'hiboundary' . sha1(uniqid('', true));
            $safeName = str_replace(array('"', '\\', "\r", "\n"), '_', $upload['name']);
            $content = (string)file_get_contents($upload['path']);
            $body = '--' . $boundary . "\r\n"
                . 'Content-Disposition: form-data; name="file"; filename="' . $safeName . '"' . "\r\n"
                . "Content-Type: application/octet-stream\r\n\r\n"
                . $content . "\r\n--" . $boundary . "--\r\n";
            $headers[] = 'Content-Type: multipart/form-data; boundary=' . $boundary;
        }
    }
    if ($idem !== null && $method === 'POST') {
        $headers[] = 'Idempotency-Key: ' . $idem;
    }
    if ($timeout <= 0) {
        $timeout = $upload !== null ? 300 : $C['timeout'];
    }

    $netTries = 0;
    $tries503 = 0;
    for (;;) {
        $r = http_do($method, $url, $headers, $body, $timeout);
        $r['json'] = json_or_null($r['raw']);
        $code = $r['status'];
        vlog($method . ' ' . $path . ' -> ' . $code);
        if ($code === 401) {
            stop(EX_ABORT, '401 from Go Help Desk on ' . $method . ' ' . $path . ': the API key is revoked or expired');
        }
        if ($code === 429 || $code === 503) {
            if ($code === 503) {
                $tries503++;
                if ($tries503 >= 10) {
                    return $r;
                }
            }
            $secs = retry_seconds($r['headers']);
            say('waiting ' . $secs . 's (rate limit: ' . error_message($r) . ')');
            sleep($secs);
            continue;
        }
        if (($code === 0 || $code === 500 || $code === 502 || $code === 504) && $netTries < 5) {
            $delay = 2 << $netTries;
            $netTries++;
            vlog('retry in ' . $delay . 's after ' . ($code === 0 ? 'network error' : 'HTTP ' . $code));
            sleep($delay);
            continue;
        }
        return $r;
    }
}

function ok2xx(array $r)
{
    return $r['status'] >= 200 && $r['status'] < 300;
}

/* Pre-flight calls: any failure ends the run with exit 3, naming the problem. */
function need_ok(array $r, $what)
{
    if (ok2xx($r)) {
        return $r['json'];
    }
    if ($r['status'] === 403) {
        stop(EX_REFUSED, $what . ' refused (403): ' . error_message($r) . '. Check the scopes of the key.');
    }
    stop(EX_REFUSED, $what . ' failed: ' . error_message($r));
}

function idem_key($letter, $id)
{
    return 'hesk-' . $GLOBALS['C']['idprefix'] . '-' . $letter . '-' . $id;
}

/* ------------------------------------------------------------------ state file */

function state_setup()
{
    global $ST, $C;
    $ST = array(
        'path' => $C['state'], 'fh' => null, 'need_nl' => false, 'header' => null,
        'tickets' => array(), 'replies' => array(), 'notes' => array(), 'history' => array(),
        'atts' => array(), 'tags' => array(), 'final' => array(),
    );
    $write = $C['mode'] === 'real' || ($C['mode'] === 'attachments-only' && !$C['dry']);
    $exists = is_file($C['state']);
    if ($C['mode'] === 'attachments-only' && !$exists) {
        stop(EX_USAGE, '--attachments-only needs the state file, and there is none at ' . $C['state']);
    }
    if ($write) {
        $fh = fopen($C['state'], 'a+b');
        if ($fh === false) {
            stop(EX_USAGE, 'cannot open state file ' . $C['state']);
        }
        if (!flock($fh, LOCK_EX | LOCK_NB)) {
            stop(EX_USAGE, 'another run is using this state file: ' . $C['state']);
        }
        rewind($fh);
        $data = (string)stream_get_contents($fh);
        $ST['fh'] = $fh;
    } else {
        $data = $exists ? (string)file_get_contents($C['state']) : '';
    }
    if ($data !== '' && substr($data, -1) !== "\n") {
        $ST['need_nl'] = true;
    }
    $lines = explode("\n", $data);
    $last = array_pop($lines);
    if ($last !== null && $last !== '' && !$ST['need_nl']) {
        $ST['need_nl'] = true;
    }
    foreach ($lines as $line) {
        $line = trim($line);
        if ($line === '') {
            continue;
        }
        $rec = json_decode($line, true);
        if (!is_array($rec)) {
            warn_msg('ignoring a damaged line in the state file');
            continue;
        }
        state_apply($rec);
    }
    if ($ST['header'] !== null) {
        if ($ST['header']['target'] !== $C['target'] || $ST['header']['hesk_db'] !== hesk_db_id()) {
            stop(EX_USAGE, 'this state file belongs to another target or HESK database (' . $ST['header']['target'] . ', ' . $ST['header']['hesk_db'] . '). Use another --state file.');
        }
    }
}

function hesk_db_id()
{
    $C = $GLOBALS['C'];
    return $C['db_name'] . '@' . $C['db_host'] . '/' . $C['pfix'];
}

function state_apply(array $rec)
{
    global $ST;
    switch (isset($rec['kind']) ? $rec['kind'] : '') {
        case 'header':
            $ST['header'] = $rec;
            break;
        case 'ticket':
            $ST['tickets'][(int)$rec['hesk']] = $rec;
            break;
        case 'reply':
            $ST['replies'][(int)$rec['hesk']] = $rec;
            break;
        case 'note':
            $ST['notes'][(int)$rec['hesk']] = $rec;
            break;
        case 'history':
            $ST['history'][(int)$rec['t']] = $rec;
            break;
        case 'attachment':
            $ST['atts'][(int)$rec['t'] . ':' . (isset($rec['hesk']) ? (string)$rec['hesk'] : 'message')] = $rec;
            break;
        case 'tag':
            $ST['tags'][(int)$rec['t']][$rec['name']] = true;
            break;
        case 'final':
            $ST['final'][(int)$rec['t']] = $rec;
            break;
    }
}

function state_write(array $rec)
{
    global $ST;
    if ($ST['fh'] === null) {
        stop(EX_BUG, 'internal error: state written without the state file open');
    }
    $line = jenc($rec) . "\n";
    if ($ST['need_nl']) {
        $line = "\n" . $line;
        $ST['need_nl'] = false;
    }
    fwrite($ST['fh'], $line);
    fflush($ST['fh']);
    if (function_exists('fsync')) {
        fsync($ST['fh']);
    }
    state_apply($rec);
}

function state_write_header()
{
    global $ST, $C, $G;
    if ($ST['header'] !== null || $ST['fh'] === null) {
        return;
    }
    state_write(array(
        'v' => 1, 'kind' => 'header', 'target' => $C['target'], 'instance' => $G['instance'],
        'hesk_db' => hesk_db_id(), 'key_user' => $G['key_user'], 'created' => gmdate('Y-m-d\TH:i:s\Z'),
    ));
}

/* ------------------------------------------------------------------ GHD reference data and pre-flight */

/* Account lookups from G['users']: active accounts by email, staff/admin by email, all ids. */
function index_users()
{
    global $G;
    $G['active_by_email'] = array();
    $G['staff_by_email'] = array();
    $G['user_ids'] = array();
    foreach ($G['users'] as $u) {
        $G['user_ids'][(string)$u['id']] = true;
        $email = strtolower(trim((string)(isset($u['email']) ? $u['email'] : '')));
        if ($email === '' || !empty($u['disabled']) || !empty($u['service_account'])) {
            continue;
        }
        $G['active_by_email'][$email] = (string)$u['id'];
        $role = isset($u['role']) ? $u['role'] : '';
        if ($role === 'admin' || $role === 'staff') {
            $G['staff_by_email'][$email] = array('id' => (string)$u['id'], 'name' => (string)$u['display_name']);
        }
    }
}

/* Test hook: GHD reference data (users, statuses, categories) read from a file instead of the API. */
function load_offline_reference($file)
{
    global $G;
    $ref = json_decode((string)@file_get_contents($file), true);
    if (!is_array($ref)) {
        stop(EX_USAGE, 'cannot read the --offline-reference file: ' . $file);
    }
    $G['users'] = isset($ref['users']) ? $ref['users'] : array();
    $G['statuses'] = isset($ref['statuses']) ? $ref['statuses'] : array();
    $G['cats'] = isset($ref['categories']) ? $ref['categories'] : array();
    index_users();
}

function ghd_all_users()
{
    $all = array();
    $page = 1;
    for (;;) {
        $r = api('GET', '/admin/users?page=' . $page . '&per_page=200');
        $arr = need_ok($r, 'listing users');
        if (!is_array($arr) || count($arr) === 0) {
            break;
        }
        foreach ($arr as $u) {
            $all[] = $u;
        }
        $page++;
        if ($page > 5000) {
            stop(EX_REFUSED, 'users list did not end');
        }
    }
    return $all;
}

/* ------------------------------------------------------------------ HESK data */

function hesk_connect_and_load()
{
    global $C, $H;
    db_connect();
    $P = $C['pfix'];
    $H = array(
        'users' => array(), 'cats' => array(), 'cstatus' => array(), 'cfdefs' => array(),
        'cf_cols' => array(), 'sel' => array(), 'has_customers' => false,
        'parent_col' => null, 'tickets_cols' => array(), 'replies_cols' => array(),
        'notes_cols' => array(),
    );

    foreach (array('tickets', 'replies', 'notes', 'attachments', 'users', 'categories') as $t) {
        if (!table_exists($P . $t)) {
            stop(EX_HESK, 'HESK table ' . $P . $t . ' does not exist (check --db-prefix and --db-name)');
        }
    }

    $tc = table_cols($P . 'tickets');
    need_cols($tc, array('id', 'trackid', 'category', 'priority', 'subject', 'message', 'dt', 'status', 'owner'), $P . 'tickets');
    if (!isset($tc['u_name']) && !isset($tc['name'])) {
        stop(EX_HESK, 'HESK table ' . $P . 'tickets has no requester name column (u_name)');
    }
    $H['tickets_cols'] = $tc;
    $custom = array();
    foreach (array_keys($tc) as $col) {
        if (preg_match('/^custom\d+$/', $col)) {
            $custom[] = $col;
        }
    }
    sort($custom, SORT_NATURAL);
    $H['cf_cols'] = $custom;
    $nameCol = isset($tc['u_name']) ? '`u_name`' : '`name`';
    $emailCol = isset($tc['u_email']) ? '`u_email`' : '`email`';
    $tsel = $nameCol . ' AS u_name, ' . $emailCol . ' AS u_email, ' . sel_cols($tc, array('id', 'trackid', 'category', 'priority', 'subject', 'message', 'message_html',
        'dt', 'lastchange', 'closedat', 'status', 'owner', 'openedby', 'time_worked', 'archive', 'locked',
        'attachments', 'merged', 'history', 'due_date'));
    if ($custom) {
        $tsel .= ', ' . sel_cols($tc, $custom);
    }
    $since = $C['since'];
    $rows = db_all('SELECT ' . $tsel . ' FROM `' . $P . 'tickets` WHERE dt >= ? ORDER BY dt, id', 's', array($since));

    $rc = table_cols($P . 'replies');
    need_cols($rc, array('id', 'replyto', 'message', 'dt', 'staffid'), $P . 'replies');
    $H['replies_cols'] = $rc;
    $nc = table_cols($P . 'notes');
    need_cols($nc, array('id', 'ticket', 'who', 'dt', 'message'), $P . 'notes');
    $H['notes_cols'] = $nc;
    need_cols(table_cols($P . 'attachments'), array('att_id', 'ticket_id', 'saved_name', 'real_name', 'size', 'type'), $P . 'attachments');

    foreach (db_all('SELECT id, user, name, email FROM `' . $P . 'users`', '', array()) as $u) {
        $H['users'][(int)$u['id']] = array(
            'user' => clean_text($u['user']), 'name' => clean_text($u['name']),
            'email' => strtolower(trim(clean_text($u['email']))),
        );
    }

    /* HESK 3.6 categories are flat: no parent column. */
    foreach (db_all('SELECT id, name FROM `' . $P . 'categories`', '', array()) as $c) {
        $H['cats'][(int)$c['id']] = array('name' => clean_text($c['name']), 'parent' => 0);
    }

    if (table_exists($P . 'custom_statuses')) {
        foreach (db_all('SELECT id, name FROM `' . $P . 'custom_statuses`', '', array()) as $s) {
            $H['cstatus'][(int)$s['id']] = lang_name(clean_text($s['name']));
        }
    }
    $H['cprio'] = array();
    if (table_exists($P . 'custom_priorities')) {
        foreach (db_all('SELECT id, name FROM `' . $P . 'custom_priorities`', '', array()) as $p) {
            $H['cprio'][(int)$p['id']] = lang_name(clean_text($p['name']));
        }
    }
    if (table_exists($P . 'custom_fields')) {
        foreach (db_all('SELECT id, `use`, type, name FROM `' . $P . 'custom_fields`', '', array()) as $f) {
            $H['cfdefs']['custom' . (int)$f['id']] = array(
                'name' => lang_name(clean_text($f['name'])), 'type' => (string)$f['type'],
                'use' => (string)$f['use'],
            );
        }
    } elseif (!empty($C['hesk_settings']['custom_fields']) && is_array($C['hesk_settings']['custom_fields'])) {
        foreach ($C['hesk_settings']['custom_fields'] as $k => $f) {
            $H['cfdefs'][$k] = array(
                'name' => lang_name(clean_text(isset($f['name']) ? $f['name'] : $k)),
                'type' => isset($f['type']) ? (string)$f['type'] : '',
            );
        }
    }
    $H['has_customers'] = table_exists($P . 'customers') && table_exists($P . 'ticket_to_customer');
    $C['has_customers_tbl'] = $H['has_customers'];
    $GLOBALS['C'] = $C;

    /* Selection: --since, --open-only, --only. Oldest first. */
    foreach ($rows as $r) {
        $T = ticket_from_row($r);
        if ($C['open_only'] && $T['status'] === 3) {
            continue;
        }
        if ($C['only'] && !in_array(strtoupper($T['trackid']), $C['only'], true)) {
            continue;
        }
        $H['sel'][] = $T;
    }
}

function ticket_from_row(array $r)
{
    $message = (isset($r['message_html']) && trim((string)$r['message_html']) !== '') ? $r['message_html'] : $r['message'];
    $custom = array();
    foreach ($r as $k => $v) {
        if (preg_match('/^custom\d+$/', $k)) {
            $custom[$k] = $v === null ? '' : clean_text($v);
        }
    }
    return array(
        'id' => (int)$r['id'],
        'trackid' => clean_text($r['trackid']),
        'name' => clean_text($r['u_name']),
        'email' => clean_text($r['u_email']),
        'category' => (int)$r['category'],
        'priority' => clean_text($r['priority']),
        'subject' => clean_text($r['subject']),
        'text' => html_to_text(clean_text($message)),
        'dt' => (string)$r['dt'],
        'lastchange' => isset($r['lastchange']) ? (string)$r['lastchange'] : null,
        'closedat' => isset($r['closedat']) ? (string)$r['closedat'] : null,
        'status' => (int)$r['status'],
        'owner' => (int)$r['owner'],
        'openedby' => isset($r['openedby']) ? (int)$r['openedby'] : 0,
        'time_worked' => isset($r['time_worked']) ? (string)$r['time_worked'] : '00:00:00',
        'archive' => (string)(isset($r['archive']) ? $r['archive'] : '0') === '1',
        'locked' => (string)(isset($r['locked']) ? $r['locked'] : '0') === '1',
        'attachments' => isset($r['attachments']) ? (string)$r['attachments'] : '',
        'merged' => isset($r['merged']) ? clean_text($r['merged']) : '',
        'history' => isset($r['history']) ? html_to_text(clean_text($r['history'])) : '',
        'due' => isset($r['due_date']) ? (string)$r['due_date'] : null,
        'custom' => $custom,
    );
}

/* Customer replies have no name column in 3.6: the name comes from hesk_customers. */
function customer_name_of($cid)
{
    global $C;
    if ($cid <= 0 || empty($C['has_customers_tbl'])) {
        return '';
    }
    $rows = db_all('SELECT name FROM `' . $C['pfix'] . 'customers` WHERE id = ?', 'i', array($cid));
    return $rows ? clean_text($rows[0]['name']) : '';
}

function hesk_replies_of($tid)
{
    global $C, $H;
    $P = $C['pfix'];
    $rc = $H['replies_cols'];
    $sel = sel_cols($rc, array('id', 'replyto', 'message', 'message_html', 'dt', 'attachments', 'staffid', 'customer_id', 'rating'));
    $out = array();
    foreach (db_all('SELECT ' . $sel . ' FROM `' . $P . 'replies` WHERE replyto = ? ORDER BY dt, id', 'i', array($tid)) as $r) {
        $msg = (isset($r['message_html']) && trim((string)$r['message_html']) !== '') ? $r['message_html'] : $r['message'];
        $out[] = array(
            'kind' => 'reply', 'id' => (int)$r['id'], 'dt' => (string)$r['dt'],
            'name' => customer_name_of(isset($r['customer_id']) ? (int)$r['customer_id'] : 0), 'staffid' => (int)$r['staffid'],
            'rating' => (string)$r['rating'], 'text' => html_to_text(clean_text($msg)),
            'attachments' => isset($r['attachments']) ? (string)$r['attachments'] : '',
        );
    }
    return $out;
}

function hesk_notes_of($tid)
{
    global $C, $H;
    $P = $C['pfix'];
    $sel = sel_cols($H['notes_cols'], array('id', 'ticket', 'who', 'dt', 'message', 'attachments'));
    $out = array();
    foreach (db_all('SELECT ' . $sel . ' FROM `' . $P . 'notes` WHERE ticket = ? ORDER BY dt, id', 'i', array($tid)) as $r) {
        $out[] = array(
            'kind' => 'note', 'id' => (int)$r['id'], 'dt' => (string)$r['dt'],
            'name' => '', 'staffid' => (int)$r['who'], 'rating' => '',
            'text' => html_to_text(clean_text($r['message'])),
            'attachments' => isset($r['attachments']) ? (string)$r['attachments'] : '',
        );
    }
    return $out;
}

/* Requester: customer tables (3.5+) when both exist, else the ticket's own columns. */
/*
 * Requester (3.6): the REQUESTER row of hesk_ticket_to_customer -> hesk_customers.
 * Without such a row: u_name / u_email, first valid address wins, the rest go in the header.
 * Other customers on the ticket go in 'ccs' ("Also on the ticket" in the header).
 */
function requester_of(array $T)
{
    static $memo = array();
    if (!isset($memo[$T['id']])) {
        $memo[$T['id']] = requester_of_fresh($T);
    }
    return $memo[$T['id']];
}

function requester_of_fresh(array $T)
{
    global $C, $H;
    $P = $C['pfix'];
    $req = array('name' => $T['name'], 'email' => null, 'raw' => '', 'ccs' => array(), 'invalid' => false);
    if ($H['has_customers']) {
        $rows = db_all(
            'SELECT c.name, c.email, tc.customer_type FROM `' . $P . 'ticket_to_customer` tc JOIN `' . $P . 'customers` c ON c.id = tc.customer_id WHERE tc.ticket_id = ? ORDER BY tc.id',
            'i',
            array($T['id'])
        );
        $requester = null;
        foreach ($rows as $row) {
            if ($requester === null && $row['customer_type'] === 'REQUESTER') {
                $requester = $row;
            }
        }
        if ($requester !== null) {
            $req['name'] = clean_text($requester['name']) !== '' ? clean_text($requester['name']) : $T['name'];
            $req['raw'] = trim(clean_text($requester['email']));
            $req['email'] = clean_email($req['raw']);
            $req['invalid'] = $req['email'] === null && $req['raw'] !== '';
            foreach ($rows as $row) {
                if ($row !== $requester) {
                    $e = trim(clean_text($row['email']));
                    $label = trim(clean_text($row['name']));
                    $req['ccs'][] = ($label !== '' ? $label . ' ' : '') . ($e !== '' ? '<' . $e . '>' : '');
                }
            }
            return $req;
        }
    }
    $addresses = split_addresses($T['email']);
    $chosen = null;
    foreach ($addresses as $i => $a) {
        $valid = clean_email($a);
        if ($valid !== null) {
            $chosen = $valid;
            $req['raw'] = $a;
            unset($addresses[$i]);
            break;
        }
    }
    if ($chosen === null) {
        $req['raw'] = trim($T['email']);
        $req['invalid'] = $req['raw'] !== '';
        return $req;
    }
    $req['email'] = $chosen;
    $req['ccs'] = array_values($addresses);
    return $req;
}

/* Attachment plan for one ticket: ownership from the text columns, rows from the table. */
function attachment_plan(array $T, array $replies, array $notes)
{
    global $C, $H;
    $P = $C['pfix'];
    $own = array();
    $sources = array(array('ticket', $T['attachments']));
    foreach ($replies as $r) {
        $sources[] = array('reply:' . $r['id'], $r['attachments']);
    }
    foreach ($notes as $n) {
        $sources[] = array('note:' . $n['id'], $n['attachments']);
    }
    foreach ($sources as $src) {
        foreach (explode(',', (string)$src[1]) as $seg) {
            if ($seg === '' || ($p = strpos($seg, '#')) === false) {
                continue;
            }
            $id = (int)substr($seg, 0, $p);
            if ($id > 0 && !isset($own[$id])) {
                $own[$id] = $src[0];
            }
        }
    }
    $rows = db_all(
        'SELECT att_id, saved_name, real_name, size FROM `' . $P . 'attachments` WHERE ticket_id = ? ORDER BY att_id',
        's',
        array($T['trackid'])
    );
    $items = array();
    $have = array();
    $dir = $C['attach_dir'];
    foreach ($rows as $r) {
        $id = (int)$r['att_id'];
        $have[$id] = true;
        $owner = isset($own[$id]) ? $own[$id] : 'orphan';
        $path = $dir . '/' . $r['saved_name'];
        $item = array(
            'att_id' => $id, 'owner' => $owner, 'real' => clean_text($r['real_name']),
            'name' => safe_att_name(clean_text($r['real_name'])), 'path' => $path,
            'size' => (int)$r['size'], 'reason' => 'upload',
        );
        if ($owner === 'orphan') {
            $item['reason'] = 'orphan';
        } elseif (!is_file($path) || !is_readable($path)) {
            $item['reason'] = 'missing_file';
        } elseif ($GLOBALS['G']['attach_max'] > 0 && filesize($path) > $GLOBALS['G']['attach_max']) {
            $item['reason'] = 'too_large';
        }
        $items[] = $item;
    }
    foreach ($own as $id => $owner) {
        if (!isset($have[$id])) {
            $items[] = array('att_id' => $id, 'owner' => $owner, 'real' => '', 'name' => '', 'path' => null, 'size' => 0, 'reason' => 'missing_row');
        }
    }
    usort($items, function ($a, $b) {
        return $a['att_id'] - $b['att_id'];
    });
    $ticketNames = array();
    $replyNames = array();
    foreach ($items as $it) {
        if ($it['owner'] === 'ticket' && $it['real'] !== '') {
            $ticketNames[] = hdr_value($it['real']);
        }
    }
    return array('items' => $items, 'ticket_names' => $ticketNames);
}

/* ------------------------------------------------------------------ mapping */

function cat_find(array $cats, $name, $activeOnly)
{
    $want = strtolower(trim($name));
    foreach ($cats as $c) {
        if (($c['active'] || !$activeOnly) && strtolower(trim($c['name'])) === $want) {
            return $c;
        }
    }
    return null;
}

function type_find(array $cat, $name, $activeOnly)
{
    $want = strtolower(trim($name));
    foreach ($cat['types'] as $t) {
        if (($t['active'] || !$activeOnly) && strtolower(trim($t['name'])) === $want) {
            return $t;
        }
    }
    return null;
}

/* 3.3 auto-match. Returns array(category_id, type_id, path) or null. */
function cat_match(array $cats, $name, $parentName, $activeOnly)
{
    if ($parentName !== null) {
        $p = cat_find($cats, $parentName, $activeOnly);
        if ($p !== null) {
            $t = type_find($p, $name, $activeOnly);
            if ($t !== null) {
                return array('category_id' => $p['id'], 'type_id' => $t['id'], 'path' => $p['name'] . ' > ' . $t['name']);
            }
        }
    }
    $c = cat_find($cats, $name, $activeOnly);
    if ($c !== null) {
        return array('category_id' => $c['id'], 'type_id' => null, 'path' => $c['name']);
    }
    if ($parentName !== null) {
        $p = cat_find($cats, $parentName, $activeOnly);
        if ($p !== null) {
            return array('category_id' => $p['id'], 'type_id' => null, 'path' => $p['name']);
        }
    }
    return null;
}

/* Resolve "A > B > C" or a uuid to category, type and item ids (active nodes only). */
function resolve_cat_path(array $cats, $text)
{
    $text = trim((string)$text);
    if (is_uuid($text)) {
        foreach ($cats as $c) {
            if ($c['id'] === strtolower($text) && $c['active']) {
                return array('category_id' => $c['id'], 'type_id' => null, 'item_id' => null, 'path' => $c['name']);
            }
        }
        return null;
    }
    $parts = array_map('trim', explode('>', $text));
    $c = cat_find($cats, $parts[0], true);
    if ($c === null) {
        return null;
    }
    if (count($parts) === 1) {
        return array('category_id' => $c['id'], 'type_id' => null, 'item_id' => null, 'path' => $c['name']);
    }
    $t = type_find($c, $parts[1], true);
    if ($t === null) {
        return null;
    }
    if (count($parts) === 2) {
        return array('category_id' => $c['id'], 'type_id' => $t['id'], 'item_id' => null, 'path' => $c['name'] . ' > ' . $t['name']);
    }
    if (count($parts) === 3) {
        foreach ($t['items'] as $it) {
            if ($it['active'] && strtolower($it['name']) === strtolower($parts[2])) {
                return array('category_id' => $c['id'], 'type_id' => $t['id'], 'item_id' => $it['id'], 'path' => $text);
            }
        }
    }
    return null;
}

function status_find_name(array $statuses, $name)
{
    $want = strtolower(trim($name));
    foreach ($statuses as $s) {
        if ($s['active'] && strtolower(trim($s['name'])) === $want) {
            return $s;
        }
    }
    return null;
}

function hesk_cat_key(array $H, $catId)
{
    return isset($H['cats'][$catId]) ? (string)$catId : '0';
}

function default_status_name($n, $resolvedAs)
{
    switch ($n) {
        case 0: return 'New';
        case 1: return 'In Progress';
        case 2: return 'Pending';
        case 3: return $resolvedAs === 'resolved' ? 'Resolved' : 'Closed';
        case 4: return 'In Progress';
        case 5: return 'Pending';
    }
    return null;
}

function status_label(array $H, $n)
{
    if (isset(HESK_STATUS_LABEL[$n])) {
        return HESK_STATUS_LABEL[$n];
    }
    if (isset($H['cstatus'][$n])) {
        return $H['cstatus'][$n];
    }
    return null;
}

/* Builds the map file content from the selection and GHD reference data. */
function map_build(array $old)
{
    global $C, $G, $H;
    $sel = $H['sel'];
    $catCount = array();
    $statCount = array();
    $ownCount = array();
    $prioCount = array();
    foreach ($sel as $T) {
        $ck = hesk_cat_key($H, $T['category']);
        $catCount[$ck] = isset($catCount[$ck]) ? $catCount[$ck] + 1 : 1;
        $sk = (string)$T['status'];
        $statCount[$sk] = isset($statCount[$sk]) ? $statCount[$sk] + 1 : 1;
        if ($T['owner'] > 0) {
            $ok = (string)$T['owner'];
            $ownCount[$ok] = isset($ownCount[$ok]) ? $ownCount[$ok] + 1 : 1;
        }
        $pk = $T['priority'];
        $prioCount[$pk] = isset($prioCount[$pk]) ? $prioCount[$pk] + 1 : 1;
    }

    $cats = array();
    $catsList = isset($G['cats']) ? $G['cats'] : array();
    foreach ($catCount as $ck => $n) {
        $entry = array('hesk_name' => '(deleted category)', 'hesk_parent' => null, 'tickets' => $n,
            'ghd' => null, 'source' => 'auto');
        if ($ck !== '0') {
            $hc = $H['cats'][(int)$ck];
            $parentName = null;
            if ($hc['parent'] > 0 && isset($H['cats'][$hc['parent']])) {
                $parentName = $H['cats'][$hc['parent']]['name'];
            }
            $entry['hesk_name'] = $hc['name'];
            $entry['hesk_parent'] = $parentName;
            $m = cat_match($catsList, $hc['name'], $parentName, true);
            if ($m !== null) {
                $entry['ghd'] = array('category_id' => $m['category_id'], 'type_id' => $m['type_id'], 'item_id' => null, 'path' => $m['path']);
            } else {
                $am = cat_match($catsList, $hc['name'], $parentName, false);
                if ($am !== null) {
                    $entry['archived'] = true;
                    $entry['archived_path'] = $am['path'];
                }
            }
        }
        $cats[$ck] = $entry;
    }

    $stats = array();
    foreach ($statCount as $sk => $n) {
        $sn = (int)$sk;
        $entry = array('hesk_name' => null, 'tickets' => $n, 'ghd' => null, 'source' => 'auto');
        $builtin = isset(HESK_STATUS_LABEL[$sn]);
        if ($builtin) {
            $entry['hesk_name'] = HESK_STATUS_LABEL[$sn];
        } elseif (isset($H['cstatus'][$sn])) {
            $entry['hesk_name'] = $H['cstatus'][$sn];
        } else {
            $entry['hesk_name'] = '(unknown status ' . $sn . ')';
        }
        /* Status 3 follows --resolved-as, so it skips the name match. */
        if ($sn !== 3 && $entry['hesk_name'] !== null && strpos($entry['hesk_name'], '(unknown') !== 0) {
            $s = status_find_name($G['statuses'], $entry['hesk_name']);
            if ($s !== null) {
                $entry['ghd'] = array('status_id' => $s['id'], 'name' => $s['name']);
            }
        }
        if ($entry['ghd'] === null && $builtin) {
            $dn = default_status_name($sn, $C['resolved_as']);
            $s = $dn !== null ? status_find_name($G['statuses'], $dn) : null;
            $entry['source'] = 'default';
            if ($s !== null) {
                $entry['ghd'] = array('status_id' => $s['id'], 'name' => $s['name']);
            }
        }
        $stats[(string)$sn] = $entry;
    }

    $prios = array();
    foreach ($prioCount as $pk => $n) {
        $p = ctype_digit((string)$pk) && isset(PRIO_BY_HESK[(int)$pk]) ? (int)$pk : null;
        $prios[(string)$pk] = array(
            'hesk_name' => prio_label($pk),
            'tickets' => $n,
            'ghd' => $p !== null ? PRIO_BY_HESK[$p] : null,
            'source' => 'auto',
        );
    }

    $owners = array();
    foreach ($ownCount as $ok => $n) {
        $u = isset($H['users'][(int)$ok]) ? $H['users'][(int)$ok] : null;
        $entry = array(
            'hesk_user' => $u !== null ? $u['user'] : null,
            'hesk_name' => $u !== null ? $u['name'] : '(unknown)',
            'hesk_email' => $u !== null ? $u['email'] : null,
            'tickets' => $n,
            'ghd' => null,
            'source' => 'auto',
        );
        if ($u !== null && $u['email'] !== '' && isset($G['staff_by_email'][$u['email']])) {
            $s = $G['staff_by_email'][$u['email']];
            $entry['ghd'] = array('user_id' => $s['id'], 'display_name' => $s['name']);
        }
        $owners[$ok] = $entry;
    }

    $custom = array();
    foreach ($H['cf_cols'] as $col) {
        if (isset($H['cfdefs'][$col]) && $H['cfdefs'][$col]['use'] === '0') {
            continue;
        }
        $name = isset($H['cfdefs'][$col]) ? $H['cfdefs'][$col]['name'] : $col;
        $custom[$col] = array('hesk_name' => $name, 'ghd_field_id' => null);
    }

    /* Edited entries survive a refresh. */
    $new =array('categories' => $cats, 'statuses' => $stats, 'priorities' => $prios, 'owners' => $owners, 'custom_fields' => $custom);
    foreach ($new as $section => $entries) {
        if (!isset($old[$section]) || !is_array($old[$section])) {
            continue;
        }
        foreach ($old[$section] as $key => $oldEntry) {
            if (!is_array($oldEntry) || !isset($oldEntry['source']) || $oldEntry['source'] !== 'manual') {
                continue;
            }
            if (isset($entries[$key])) {
                $entries[$key]['ghd'] = isset($oldEntry['ghd']) ? $oldEntry['ghd'] : null;
                $entries[$key]['source'] = 'manual';
            } else {
                $entries[$key] = $oldEntry;
            }
        }
        $new[$section] = $entries;
    }
    /* Custom field ids typed in by a person. */
    if (isset($old['custom_fields']) && is_array($old['custom_fields'])) {
        foreach ($old['custom_fields'] as $key => $oe) {
            if (isset($new['custom_fields'][$key]) && isset($oe['ghd_field_id'])) {
                $new['custom_fields'][$key]['ghd_field_id'] = $oe['ghd_field_id'];
            }
        }
    }

    return array(
        'version' => 1,
        'generated' => gmdate('Y-m-d\TH:i:s\Z'),
        'target' => $C['target'],
        'fallback_category' => isset($old['fallback_category']) ? $old['fallback_category'] : null,
        'fallback_status' => isset($old['fallback_status']) ? $old['fallback_status'] : null,
        'categories' => (object)$new['categories'],
        'statuses' => (object)$new['statuses'],
        'priorities' => (object)$new['priorities'],
        'owners' => (object)$new['owners'],
        'custom_fields' => (object)$new['custom_fields'],
    );
}

function write_json_file($path, $data)
{
    $s = json_encode($data, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
    if ($s === false) {
        stop(EX_BUG, 'internal error: cannot encode ' . $path);
    }
    /* Two-space indent, as in the design. Pretty print uses four. */
    $s = preg_replace_callback('/^( +)/m', function ($m) {
        return str_repeat(' ', intdiv(strlen($m[1]), 2));
    }, $s);
    $tmp = $path . '.tmp';
    if (file_put_contents($tmp, $s . "\n") === false || !rename($tmp, $path)) {
        stop(EX_USAGE, 'cannot write ' . $path);
    }
}

/*
 * Resolves the map to ids. Returns the resolved table, and the unmapped lists.
 * strict = real run: caller refuses on missing categories or statuses without a fallback.
 */
function map_resolve(array $map, $strict)
{
    global $C, $G, $H;
    $R = array('cat' => array(), 'status' => array(), 'prio' => array(), 'owner' => array(), 'custom' => array(),
        'fb_cat' => null, 'fb_status' => null, 'missing_cat' => array(), 'missing_status' => array(),
        'unmapped_owner' => array(), 'unmapped_prio' => array());
    $cats = isset($G['cats']) ? $G['cats'] : array();
    $statuses = isset($G['statuses']) ? $G['statuses'] : array();

    $fbCat = $C['fb_cat'] !== null ? $C['fb_cat'] : (isset($map['fallback_category']) ? $map['fallback_category'] : null);
    if ($fbCat !== null) {
        $R['fb_cat'] = resolve_cat_path($cats, $fbCat);
        if ($R['fb_cat'] === null && $strict) {
            stop(EX_REFUSED, 'the fallback category "' . $fbCat . '" does not match an active category in Go Help Desk');
        }
    }
    $fbStatus = $C['fb_status'] !== null ? $C['fb_status'] : (isset($map['fallback_status']) ? $map['fallback_status'] : null);
    if ($fbStatus !== null) {
        $R['fb_status'] = resolve_status($statuses, array('name' => $fbStatus));
        if ($R['fb_status'] === null && $strict) {
            stop(EX_REFUSED, 'the fallback status "' . $fbStatus . '" does not match an active status in Go Help Desk');
        }
    }

    $catEntries = isset($map['categories']) ? (array)$map['categories'] : array();
    $countCats = array();
    foreach ($H['sel'] as $T) {
        $ck = hesk_cat_key($H, $T['category']);
        $countCats[$ck] = true;
    }
    foreach (array_keys($countCats) as $ck) {
        $entry = isset($catEntries[$ck]) ? (array)$catEntries[$ck] : null;
        $res = null;
        if ($entry !== null && isset($entry['ghd']) && is_array($entry['ghd'])) {
            $g = $entry['ghd'];
            if (!empty($g['category_id']) && is_uuid($g['category_id'])) {
                $res = resolve_cat_path($cats, $g['category_id']);
                if ($res !== null && !empty($g['type_id'])) {
                    $res['type_id'] = (string)$g['type_id'];
                }
            } elseif (!empty($g['path'])) {
                $res = resolve_cat_path($cats, $g['path']);
            } elseif (!empty($g['name'])) {
                $res = resolve_cat_path($cats, $g['name']);
            }
        }
        if ($res !== null) {
            $R['cat'][$ck] = $res;
        } else {
            $R['cat'][$ck] = null;
            $name = $entry !== null && isset($entry['hesk_name']) ? $entry['hesk_name'] : $ck;
            $R['missing_cat'][] = array('hesk' => $ck, 'name' => $name,
                'tickets' => $entry !== null && isset($entry['tickets']) ? (int)$entry['tickets'] : 0);
        }
    }

    $statEntries = isset($map['statuses']) ? (array)$map['statuses'] : array();
    $countStat = array();
    foreach ($H['sel'] as $T) {
        $countStat[(string)$T['status']] = true;
    }
    foreach (array_keys($countStat) as $sk) {
        $entry = isset($statEntries[$sk]) ? (array)$statEntries[$sk] : null;
        $res = null;
        if ($entry !== null && isset($entry['ghd']) && is_array($entry['ghd'])) {
            $res = resolve_status($statuses, $entry['ghd']);
        }
        $R['status'][$sk] = $res;
        if ($res === null) {
            $name = $entry !== null && isset($entry['hesk_name']) ? $entry['hesk_name'] : $sk;
            $R['missing_status'][] = array('hesk' => $sk, 'name' => $name,
                'tickets' => $entry !== null && isset($entry['tickets']) ? (int)$entry['tickets'] : 0);
        }
    }

    $prioEntries = isset($map['priorities']) ? (array)$map['priorities'] : array();
    foreach ($H['sel'] as $T) {
        $pk = $T['priority'];
        if (isset($R['prio'][$pk])) {
            continue;
        }
        $val = null;
        if (isset($prioEntries[$pk]) && is_array($prioEntries[$pk]) && isset($prioEntries[$pk]['ghd'])) {
            $cand = strtolower((string)$prioEntries[$pk]['ghd']);
            if (in_array($cand, array('critical', 'high', 'medium', 'low'), true)) {
                $val = $cand;
            }
        }
        if ($val === null) {
            $R['unmapped_prio'][] = array('hesk' => $pk, 'tickets' => 0);
            $val = 'medium';
        }
        $R['prio'][$pk] = $val;
    }
    foreach ($R['unmapped_prio'] as $i => $u) {
        $count = 0;
        foreach ($H['sel'] as $T) {
            if ($T['priority'] === $u['hesk']) {
                $count++;
            }
        }
        $R['unmapped_prio'][$i]['tickets'] = $count;
    }

    $ownEntries = isset($map['owners']) ? (array)$map['owners'] : array();
    foreach ($H['sel'] as $T) {
        if ($T['owner'] <= 0) {
            continue;
        }
        $ok = (string)$T['owner'];
        if (isset($R['owner'][$ok])) {
            continue;
        }
        $uid = null;
        $entry = isset($ownEntries[$ok]) ? (array)$ownEntries[$ok] : null;
        if ($entry !== null && isset($entry['ghd']) && is_array($entry['ghd'])) {
            $g = $entry['ghd'];
            if (!empty($g['user_id']) && isset($G['user_ids'][(string)$g['user_id']])) {
                $uid = (string)$g['user_id'];
            } elseif (!empty($g['email']) && isset($G['staff_by_email'][strtolower($g['email'])])) {
                $uid = $G['staff_by_email'][strtolower($g['email'])]['id'];
            }
        }
        $R['owner'][$ok] = $uid;
        if ($uid === null) {
            $u = isset($H['users'][(int)$ok]) ? $H['users'][(int)$ok] : array('user' => null, 'email' => null);
            $R['unmapped_owner'][] = array('hesk_id' => (int)$ok, 'user' => $u['user'], 'email' => $u['email'],
                'tickets' => 0);
        }
    }
    foreach ($R['unmapped_owner'] as $i => $u) {
        $count = 0;
        foreach ($H['sel'] as $T) {
            if ((string)$T['owner'] === (string)$u['hesk_id']) {
                $count++;
            }
        }
        $R['unmapped_owner'][$i]['tickets'] = $count;
    }

    $customEntries = isset($map['custom_fields']) ? (array)$map['custom_fields'] : array();
    foreach ($H['cf_cols'] as $col) {
        if (isset($H['cfdefs'][$col]) && $H['cfdefs'][$col]['use'] === '0') {
            continue;
        }
        $fid = null;
        if (isset($customEntries[$col]) && is_array($customEntries[$col]) && isset($customEntries[$col]['ghd_field_id'])) {
            $cand = (string)$customEntries[$col]['ghd_field_id'];
            if (is_uuid($cand)) {
                $fid = strtolower($cand);
            }
        }
        $R['custom'][$col] = $fid;
    }
    return $R;
}

function resolve_status(array $statuses, array $g)
{
    if (!empty($g['status_id'])) {
        foreach ($statuses as $s) {
            if ($s['active'] && $s['id'] === strtolower((string)$g['status_id'])) {
                return array('status_id' => $s['id'], 'name' => $s['name']);
            }
        }
        return null;
    }
    if (!empty($g['name'])) {
        $s = status_find_name($statuses, (string)$g['name']);
        if ($s !== null) {
            return array('status_id' => $s['id'], 'name' => $s['name']);
        }
    }
    return null;
}

/* ------------------------------------------------------------------ ticket text */

function requester_line(array $req)
{
    $name = hdr_value($req['name']);
    $addr = $req['email'] !== null ? $req['email'] : hdr_value($req['raw']);
    if ($addr === '') {
        return $name !== '' ? $name : '(none)';
    }
    return ($name !== '' ? $name . ' ' : '') . '<' . $addr . '>';
}

function prio_label($value)
{
    global $H;
    $v = (string)$value;
    if (ctype_digit($v) && isset(PRIO_LABEL[(int)$v])) {
        return PRIO_LABEL[(int)$v];
    }
    if (isset($H['cprio'][(int)$v])) {
        return $H['cprio'][(int)$v];
    }
    return 'Unknown';
}

/* Staff collaborators (names) and linked HESK tickets (trackids). Other side tables are not migrated. */
function hesk_extra_lines(array $T)
{
    global $C;
    static $memo = array();
    if (isset($memo[$T['id']])) {
        return $memo[$T['id']];
    }
    $P = $C['pfix'];
    $out = array('collaborators' => array(), 'linked' => array());
    if (table_exists($P . 'ticket_to_collaborator') && table_exists($P . 'users')) {
        foreach (db_all('SELECT u.name FROM `' . $P . 'ticket_to_collaborator` c JOIN `' . $P . 'users` u ON u.id = c.user_id WHERE c.ticket_id = ?', 'i', array($T['id'])) as $r) {
            $out['collaborators'][] = clean_text($r['name']);
        }
    }
    if (table_exists($P . 'linked_tickets')) {
        $rows = db_all(
            'SELECT t.trackid FROM `' . $P . 'linked_tickets` l JOIN `' . $P . 'tickets` t ON t.id = l.ticket_id2 WHERE l.ticket_id1 = ? '
            . 'UNION SELECT t.trackid FROM `' . $P . 'linked_tickets` l JOIN `' . $P . 'tickets` t ON t.id = l.ticket_id1 WHERE l.ticket_id2 = ?',
            'ii',
            array($T['id'], $T['id'])
        );
        foreach ($rows as $r) {
            $out['linked'][] = clean_text($r['trackid']);
        }
    }
    $memo[$T['id']] = $out;
    return $out;
}

function ticket_header(array $T, array $req, array $plan, array $R)
{
    global $C, $G, $H;
    $L = array();
    $L[] = '[Imported from HESK]';
    $L[] = 'HESK-Ticket: ' . $T['trackid'];
    $L[] = 'HESK-Opened: ' . dt_with_zone($T['dt']);
    $L[] = 'HESK-Requester: ' . requester_line($req);
    if (!empty($req['ccs'])) {
        $L[] = 'Also on the ticket: ' . hdr_value(implode(', ', $req['ccs']));
    }
    $ck = hesk_cat_key($H, $T['category']);
    if ($ck === '0') {
        $cat = '(deleted category) (id ' . $T['category'] . ')';
    } else {
        $hc = $H['cats'][$T['category']];
        $parent = $hc['parent'] > 0 && isset($H['cats'][$hc['parent']]) ? $H['cats'][$hc['parent']]['name'] . ' > ' : '';
        $cat = $parent . hdr_value($hc['name']) . ' (id ' . $T['category'] . ')';
    }
    $L[] = 'HESK-Category: ' . $cat;
    $label = status_label($H, $T['status']);
    $L[] = 'HESK-Status: ' . ($label !== null ? hdr_value($label) : '(unknown status)') . ' (' . $T['status'] . ')';
    $L[] = 'HESK-Priority: ' . hdr_value(prio_label($T['priority'])) . ' (' . hdr_value($T['priority']) . ')';
    if ($T['owner'] <= 0) {
        $L[] = 'HESK-Owner: (none)';
    } else {
        $u = isset($H['users'][$T['owner']]) ? $H['users'][$T['owner']] : null;
        if ($u === null) {
            $owner = 'unknown (id ' . $T['owner'] . ')';
            $matched = false;
        } else {
            $owner = hdr_value($u['name']) . ' (' . hdr_value($u['user']) . ')' . ($u['email'] !== '' ? ' <' . $u['email'] . '>' : '');
            $matched = $u['email'] !== '' && isset($G['staff_by_email'][$u['email']]);
        }
        if (!$matched) {
            $owner .= ' - no matching account';
        }
        $L[] = 'HESK-Owner: ' . $owner;
    }
    if ($T['openedby'] > 0) {
        $u = isset($H['users'][$T['openedby']]) ? $H['users'][$T['openedby']] : null;
        $L[] = 'HESK-Opened-By: staff ' . ($u !== null ? hdr_value($u['name']) . ' (' . hdr_value($u['user']) . ')' : 'unknown (id ' . $T['openedby'] . ')');
    }
    $L[] = 'HESK-Last-Change: ' . dt_with_zone($T['lastchange']);
    if (dt_with_zone($T['closedat']) !== null) {
        $L[] = 'HESK-Closed: ' . dt_with_zone($T['closedat']);
    }
    if (dt_with_zone($T['due']) !== null) {
        $L[] = 'HESK-Due: ' . dt_with_zone($T['due']);
    }
    if ($T['time_worked'] !== '' && $T['time_worked'] !== '00:00:00') {
        $L[] = 'HESK-Time-Worked: ' . hdr_value($T['time_worked']);
    }
    if (trim($T['merged'], '# ') !== '') {
        $parts = array_filter(explode('#', $T['merged']), function ($p) {
            return trim($p) !== '';
        });
        $L[] = 'HESK-Merged-From: ' . hdr_value(implode(', ', $parts));
    }
    if ($T['archive']) {
        $L[] = 'HESK-Archived: yes';
    }
    if ($T['locked']) {
        $L[] = 'HESK-Locked: yes';
    }
    if ($plan['ticket_names']) {
        $L[] = 'HESK-Attachments: ' . implode(', ', $plan['ticket_names']);
    }
    $extra = hesk_extra_lines($T);
    if ($extra['collaborators']) {
        $L[] = 'Collaborators: ' . hdr_value(implode(', ', $extra['collaborators']));
    }
    if ($extra['linked']) {
        $L[] = 'Linked HESK tickets: ' . hdr_value(implode(', ', $extra['linked']));
    }
    foreach ($H['cf_cols'] as $col) {
        $v = isset($T['custom'][$col]) ? $T['custom'][$col] : '';
        if (trim($v) === '') {
            continue;
        }
        $name = isset($H['cfdefs'][$col]) ? $H['cfdefs'][$col]['name'] : $col;
        $L[] = 'HESK-Custom: ' . hdr_value($name) . ' = ' . hdr_value(custom_value_text($col, $v));
    }
    $L[] = '[End of HESK header]';
    return implode("\n", $L);
}

function custom_value_text($col, $v)
{
    global $H;
    if (isset($H['cfdefs'][$col]) && $H['cfdefs'][$col]['type'] === 'date' && ctype_digit(trim($v))) {
        return date('Y-m-d', (int)$v);
    }
    return html_to_text($v);
}

/* Description: header, blank line, converted message. Returns array(text, full_text_or_null, truncated_bytes). */
function ticket_description(array $T, array $req, array $plan, array $R)
{
    $head = ticket_header($T, $req, $plan, $R);
    $text = $T['text'] !== '' ? $T['text'] : '(empty message)';
    $prefix = $head . "\n\n";
    list($body, $omitted) = fit_body($prefix, $text);
    return array($body, $omitted > 0 ? $text : null, $omitted);
}

function who_label(array $H, $staffid, $name, array $req, $isNote)
{
    if ($staffid > 0) {
        if (isset($H['users'][$staffid])) {
            return 'staff: ' . hdr_value($H['users'][$staffid]['name']) . ' (' . hdr_value($H['users'][$staffid]['user']) . ')';
        }
        return 'staff: unknown (id ' . $staffid . ')';
    }
    $who = hdr_value($name !== '' ? $name : $req['name']);
    if ($req['email'] !== null && $who === hdr_value($req['name'])) {
        $who .= ' <' . $req['email'] . '>';
    }
    return 'customer: ' . ($who !== '' ? $who : '(unknown)');
}

/* Reply or note body. Returns array(body, omitted_bytes). */
function reply_body(array $item, array $H, array $req, array $plan)
{
    $kind = $item['kind'] === 'note' ? 'note' : 'reply';
    $head = '[HESK ' . $kind . ' ' . $item['id'] . ' | ' . dt_with_zone($item['dt']) . ' | '
        . who_label($H, $item['staffid'], $item['name'], $req, $kind === 'note') . ']';
    $lines = array($head);
    $own = array();
    foreach ($plan['items'] as $it) {
        if ($it['owner'] === $kind . ':' . $item['id'] && $it['real'] !== '') {
            $own[] = hdr_value($it['real']);
        }
    }
    if ($own) {
        $lines[] = 'HESK-Attachments: ' . implode(', ', $own);
    }
    if ($kind === 'reply' && ($item['rating'] === '5' || $item['rating'] === '1')) {
        $lines[] = 'HESK-Rating: ' . ($item['rating'] === '5' ? 'helpful' : 'not helpful');
    }
    $text = $item['text'] !== '' ? $item['text'] : '(empty message)';
    list($body, $omitted) = fit_body(implode("\n", $lines) . "\n\n", $text);
    return array($body, $omitted);
}

function history_body(array $T)
{
    $text = $T['history'] !== '' ? $T['history'] : '(empty)';
    list($body, $omitted) = fit_body('[HESK history | ' . $T['trackid'] . "]\n\n", $text);
    return array($body, $omitted);
}

/* ------------------------------------------------------------------ remote search (adoption) */

function remote_find($trackid)
{
    $r = api('GET', '/tickets?' . http_build_query(array('q' => $trackid, 'scope' => 'all', 'include_closed' => 'true', 'limit' => 50)));
    if (!ok2xx($r) || !is_array($r['json'])) {
        return null;
    }
    foreach ($r['json'] as $item) {
        $desc = isset($item['description']) ? (string)$item['description'] : null;
        if ($desc === null) {
            $one = api('GET', '/tickets/' . $item['id']);
            $desc = ok2xx($one) && isset($one['json']['description']) ? (string)$one['json']['description'] : '';
        }
        if (strpos($desc, 'HESK-Ticket: ' . $trackid . "\n") !== false) {
            return array('id' => (string)$item['id'], 'tn' => isset($item['tracking_number']) ? (string)$item['tracking_number'] : null);
        }
    }
    return null;
}

/* Adopts replies, notes and the history note of a ticket found by search. */
function adopt_replies(array $T, $ghdId)
{
    global $ST;
    $r = api('GET', '/tickets/' . $ghdId . '/replies');
    if (!ok2xx($r) || !is_array($r['json'])) {
        return;
    }
    foreach ($r['json'] as $rep) {
        $body = isset($rep['body']) ? (string)$rep['body'] : '';
        $id = isset($rep['id']) ? (string)$rep['id'] : '';
        if (preg_match('/^\[HESK (reply|note) (\d+) \|/', $body, $m)) {
            $kind = $m[1];
            $hid = (int)$m[2];
            $bucket = $kind === 'reply' ? 'reply' : 'note';
            if (($kind === 'reply' && !isset($ST['replies'][$hid])) || ($kind === 'note' && !isset($ST['notes'][$hid]))) {
                state_write(array('kind' => $bucket, 'hesk' => $hid, 't' => $T['id'], 'id' => $id, 'adopted' => true));
            }
        } elseif (strpos($body, '[HESK history |') === 0) {
            if (!isset($ST['history'][$T['id']])) {
                state_write(array('kind' => 'history', 't' => $T['id'], 'id' => $id, 'adopted' => true));
            }
        }
    }
}

/* ------------------------------------------------------------------ per ticket */

function new_entry(array $T)
{
    return array('hesk_id' => $T['id'], 'trackid' => $T['trackid'], 'ghd_id' => null, 'tracking_number' => null,
        'result' => null, 'errors' => array(), 'attachments' => array(), 'notes' => array(),
        'replies' => array('done' => 0, 'total' => 0), 'notes_count' => array('done' => 0, 'total' => 0),
        'files' => array('done' => 0, 'total' => 0), 'status' => null, 'assignee' => null);
}

function err_entry(array &$E, $step, $http, $code, $message)
{
    $E['errors'][] = array('step' => $step, 'http' => $http, 'code' => $code, 'message' => $message);
    say('  ' . $step . ' FAIL(' . $http . ' ' . $code . ': ' . $message . ')');
}

function tot($group, $key, $n = 1)
{
    global $REP;
    $REP['totals'][$group][$key] += $n;
}

/* Creates the ticket. Returns the ghd id or null. Records errors in $E. */
/* The GHD status a HESK ticket maps to (manual edits included), or null. */
function target_status_name(array $T)
{
    global $RS;
    $k = (string)$T['status'];
    $s = isset($RS['status'][$k]) ? $RS['status'][$k] : null;
    if ($s === null && !empty($RS['fb_status'])) {
        $s = $RS['fb_status'];
    }
    return $s !== null ? $s['name'] : null;
}

/*
 * Requester group, decided on the GHD target status (not on the HESK status):
 *   account          requester has a GHD account: reporter_user_id, no rate limit
 *   closed_importer  target is Resolved/Closed, no account: filed for the key owner, no rate limit
 *   self             no account, --no-account self: filed for the key owner, no rate limit
 *   none             no usable address: filed for the key owner
 *   open_guest       open target, no account: reporter_email (guest path, 40 per hour)
 *   closed_guest     closed target, no account, --closed-requester guest: guest path
 */
function ticket_group(array $T)
{
    global $C, $G;
    $req = requester_of($T);
    if ($req['email'] === null) {
        return 'none';
    }
    if (isset($G['active_by_email'][$req['email']])) {
        return 'account';
    }
    $target = target_status_name($T);
    $closed = $target !== null && in_array(strtolower(trim($target)), array('closed', 'resolved'), true);
    if ($closed && $C['closed_requester'] === 'importer') {
        return 'closed_importer';
    }
    if ($C['no_account'] === 'self') {
        return 'self';
    }
    return $closed ? 'closed_guest' : 'open_guest';
}

/* Request shape (design 2.1): 1 reporter_user_id, 2 reporter_email + guest_name, 3 neither. */
function group_shape($group)
{
    if ($group === 'account') {
        return 1;
    }
    if ($group === 'open_guest' || $group === 'closed_guest') {
        return 2;
    }
    return 3;
}

/*
 * Processing order: (a) account tickets, (b) closed under the importer and no-address tickets,
 * (c) guest-path tickets, newest lastchange first. (a) and (b) stay oldest first.
 */
function import_order(array $sel)
{
    $a = array();
    $b = array();
    $c = array();
    foreach ($sel as $T) {
        $g = ticket_group($T);
        if ($g === 'account') {
            $a[] = $T;
        } elseif ($g === 'open_guest' || $g === 'closed_guest') {
            $c[] = $T;
        } else {
            $b[] = $T;
        }
    }
    usort($c, function ($x, $y) {
        $d = strcmp((string)$y['lastchange'], (string)$x['lastchange']);
        return $d !== 0 ? $d : $x['id'] - $y['id'];
    });
    return array_merge($a, $b, $c);
}

function create_ticket(array $T, array &$E, array $plan, $rs)
{
    global $C, $G, $H;
    $req = requester_of($T);
    $group = ticket_group($T);
    $shape = group_shape($group);
    $uid = $shape === 1 ? $G['active_by_email'][$req['email']] : null;
    if ($req['invalid']) {
        $E['invalid_email'] = $req['raw'];
    }

    $ck = hesk_cat_key($H, $T['category']);
    $cat = isset($rs['cat'][$ck]) ? $rs['cat'][$ck] : null;
    if ($cat === null) {
        $cat = $rs['fb_cat'];
    }
    if ($cat === null) {
        if (!empty($C['dry'])) {
            $E['notes'][] = 'no_category_target';
        } else {
            err_entry($E, 'create', 0, 'no_category', 'no category mapping and no fallback');
        }
        return null;
    }
    $prio = isset($rs['prio'][$T['priority']]) ? $rs['prio'][$T['priority']] : 'medium';

    list($subject, $subjTrunc) = fit_subject(subject_text($T));
    if ($subjTrunc) {
        $E['notes'][] = 'truncated_subject';
    }
    list($desc, $fullText, $omitted) = ticket_description($T, $req, $plan, $rs);
    if ($omitted > 0) {
        $E['notes'][] = 'truncated_message';
    }
    $E['_full_text'] = $fullText;

    $custom = array();
    foreach ($H['cf_cols'] as $col) {
        $fid = isset($rs['custom'][$col]) ? $rs['custom'][$col] : null;
        $v = isset($T['custom'][$col]) ? trim($T['custom'][$col]) : '';
        if ($fid !== null && $v !== '') {
            $custom[$fid] = hdr_value(custom_value_text($col, $v));
        }
    }

    $guest = $req['name'] !== '' ? $req['name'] : ($req['email'] !== null ? strstr($req['email'], '@', true) : 'Requester');
    $guest = cut_utf8(hdr_value($guest), CAP_GUEST_NAME);

    $build = function ($shape) use ($subject, $desc, $cat, $prio, $uid, $req, $guest, $custom) {
        $b = array('subject' => $subject, 'description' => $desc, 'format' => 'plain', 'category_id' => $cat['category_id']);
        if (!empty($cat['type_id'])) {
            $b['type_id'] = $cat['type_id'];
        }
        if (!empty($cat['item_id'])) {
            $b['item_id'] = $cat['item_id'];
        }
        $b['priority'] = $prio;
        if ($shape === 1) {
            $b['reporter_user_id'] = $uid;
        } elseif ($shape === 2) {
            $b['reporter_email'] = $req['email'];
            $b['guest_name'] = $guest;
            $b['guest_phone'] = '';
        }
        if ($custom) {
            $b['custom_fields'] = (object)$custom;
        }
        return $b;
    };

    if (!empty($C['dry'])) {
        /* Dry run with -v: show the request that a real run would send. Nothing is posted. */
        if (!empty($C['verbose'])) {
            $E['create_request'] = array('group' => $group, 'shape' => $shape, 'body' => $build($shape));
        }
        return null;
    }
    $idem = idem_key('t', $T['id']);
    $r = api('POST', '/tickets', $build($shape), $idem);
    if (!ok2xx($r) && $shape === 2 && strpos(error_message($r), 'reporter_email:') === 0) {
        $E['notes'][] = 'invalid_email';
        $shape = 3;
        $r = api('POST', '/tickets', $build(3), $idem);
    }
    if (!ok2xx($r)) {
        $msg = error_message($r);
        if ((int)$r['status'] === 400 && strpos($msg, 'guest submission is off') !== false) {
            /* A GHD build before the #858 fix. Every later guest ticket would be refused the same way, and each
             * refusal spends one of the 40 an hour, so the run stops here (the state file lets it resume). */
            err_entry($E, 'create', $r['status'], error_code($r), $msg);
            $GLOBALS['REP']['tickets'][] = finish_entry($E);
            stop(EX_REFUSED, 'this Go Help Desk refuses a guest ticket while guest submission is off, which is what a build before the #858 fix does. '
                . 'The run stopped so no more of the hour\'s 40 units are spent. On such a build, with email off, the order is: '
                . 'SMTP on, guest submission on, then SMTP off and restart (README section 2, older builds). Then run again; the state file resumes it.');
        }
        err_entry($E, 'create', $r['status'], error_code($r), $msg);
        return null;
    }
    $j = $r['json'];
    foreach ((array)(isset($j['warnings']) ? $j['warnings'] : array()) as $w) {
        /* With email off GHD files a guest ticket and sends no link (#858). That is expected: count it for the run. */
        if (isset($w['reason']) && $w['reason'] === 'no_link_sent') {
            $GLOBALS['REP']['run_notes']['guest_tickets_filed_without_link']++;
            continue;
        }
        $E['notes'][] = 'warning:' . (isset($w['field']) ? $w['field'] : 'unknown');
    }
    $tn = isset($j['tracking_number']) ? (string)$j['tracking_number'] : null;
    state_write(array('kind' => 'ticket', 'hesk' => $T['id'], 'trackid' => $T['trackid'], 'id' => (string)$j['id'], 'tn' => $tn));
    $E['tracking_number'] = $tn;
    return (string)$j['id'];
}

function subject_text(array $T)
{
    $s = trim($T['subject']);
    if ($s === '') {
        $s = '(no subject)';
    }
    if ($GLOBALS['C']['subject_prefix']) {
        $s = '[' . $T['trackid'] . '] ' . $s;
    }
    return $s;
}

function ticket_ids_state($t)
{
    global $ST;
    return isset($ST['tickets'][$t]) ? $ST['tickets'][$t]['id'] : null;
}

function step_replies(array $T, array $items, array &$E, $tid, array $plan, array $req)
{
    global $ST, $H;
    foreach ($items as $it) {
        $isNote = $it['kind'] === 'note';
        $map = $isNote ? $ST['notes'] : $ST['replies'];
        $bucket = $isNote ? 'notes' : 'replies';
        $E[$bucket === 'notes' ? 'notes_count' : 'replies']['total']++;
        if (isset($map[$it['id']])) {
            $E[$bucket === 'notes' ? 'notes_count' : 'replies']['done']++;
            continue;
        }
        list($body, $omitted) = reply_body($it, $H, $req, $plan);
        if ($omitted > 0) {
            $E['notes'][] = 'truncated_' . $it['kind'] . ':' . $it['id'];
        }
        $payload = array('body' => $body, 'format' => 'plain', 'internal' => $isNote, 'notify_customer' => false);
        $letter = $isNote ? 'n' : 'r';
        $r = api('POST', '/tickets/' . $tid . '/replies', $payload, idem_key($letter, $it['id']));
        if (!ok2xx($r)) {
            err_entry($E, $it['kind'], $r['status'], error_code($r), error_message($r));
            tot($bucket, 'failed');
            continue;
        }
        $j = $r['json'];
        if (!is_array($j) || !isset($j['notify_customer']) || $j['notify_customer'] !== false
            || notify_warning($j)) {
            stop(EX_ABORT, 'the server did not confirm notify_customer:false on ' . $it['kind'] . ' ' . $it['id'] . ' of ' . $T['trackid'] . '. Stopping: mail may be going out.');
        }
        state_write(array('kind' => $isNote ? 'note' : 'reply', 'hesk' => $it['id'], 't' => $T['id'], 'id' => (string)$j['id']));
        $E[$bucket === 'notes' ? 'notes_count' : 'replies']['done']++;
        tot($bucket, 'created');
    }
}

function notify_warning(array $j)
{
    if (empty($j['warnings']) || !is_array($j['warnings'])) {
        return false;
    }
    foreach ($j['warnings'] as $w) {
        if (isset($w['field']) && $w['field'] === 'notify_customer') {
            return true;
        }
    }
    return false;
}

function step_history(array $T, array &$E, $tid)
{
    global $ST, $C;
    if ($C['no_history'] || $T['history'] === '' || isset($ST['history'][$T['id']])) {
        return;
    }
    list($body, $omitted) = history_body($T);
    $payload = array('body' => $body, 'format' => 'plain', 'internal' => true, 'notify_customer' => false);
    $r = api('POST', '/tickets/' . $tid . '/replies', $payload, idem_key('h', $T['id']));
    if (!ok2xx($r)) {
        err_entry($E, 'history', $r['status'], error_code($r), error_message($r));
        tot('notes', 'failed');
        return;
    }
    $j = $r['json'];
    if (!is_array($j) || !isset($j['notify_customer']) || $j['notify_customer'] !== false || notify_warning($j)) {
        stop(EX_ABORT, 'the server did not confirm notify_customer:false on the history note of ' . $T['trackid'] . '. Stopping: mail may be going out.');
    }
    state_write(array('kind' => 'history', 't' => $T['id'], 'id' => (string)$j['id']));
    tot('notes', 'created');
}

/* Attachments. Returns the number of uploads made. */
function step_attachments(array $T, array &$E, $tid, array $plan, $dry)
{
    global $ST, $C;
    $items = $plan['items'];
    $todo = 0;
    foreach ($items as $it) {
        if ($it['reason'] === 'upload' && !isset($ST['atts'][$T['id'] . ':' . $it['att_id']])) {
            $todo++;
        }
    }
    $E['files']['total'] = count($items);
    if ($dry) {
        foreach ($items as $it) {
            $entry = array('hesk_att_id' => $it['att_id'], 'name' => $it['name'], 'owner' => $it['owner'],
                'result' => $it['reason'] === 'upload' ? 'would_upload' : 'skipped', 'reason' => $it['reason'] === 'upload' ? null : $it['reason']);
            $E['attachments'][] = $entry;
            if ($it['reason'] !== 'upload') {
                tot('attachments', 'skipped');
            }
        }
        return 0;
    }
    if ($todo === 0 && empty($T['_message_upload'])) {
        foreach ($items as $it) {
            if (isset($ST['atts'][$T['id'] . ':' . $it['att_id']])) {
                $E['files']['done']++;
            }
        }
        return 0;
    }

    /* Server-side names, to adopt files a lost state file did not record. */
    $srv = array();
    $list = api('GET', '/tickets/' . $tid . '/attachments');
    if (ok2xx($list) && is_array($list['json'])) {
        foreach ($list['json'] as $a) {
            $fn = (string)$a['filename'];
            $srv[$fn] = isset($srv[$fn]) ? $srv[$fn] + 1 : 1;
            $srv[$fn . '.zip'] = $srv[$fn . '.zip'] ?? 0;
        }
    }

    $uploads = 0;
    foreach ($items as $it) {
        $key = $T['id'] . ':' . $it['att_id'];
        if (isset($ST['atts'][$key])) {
            $E['files']['done']++;
            continue;
        }
        if ($it['reason'] !== 'upload') {
            $E['attachments'][] = array('hesk_att_id' => $it['att_id'], 'name' => $it['name'], 'owner' => $it['owner'],
                'result' => 'skipped', 'reason' => $it['reason']);
            tot('attachments', 'skipped');
            continue;
        }
        $name = $it['name'];
        if (!empty($srv[$name]) || !empty($srv[$name . '.zip'])) {
            if (!empty($srv[$name])) {
                $srv[$name]--;
            } else {
                $srv[$name . '.zip']--;
            }
            state_write(array('kind' => 'attachment', 'hesk' => $it['att_id'], 't' => $T['id'], 'owner' => $it['owner'], 'id' => null, 'name' => $name, 'adopted' => true));
            $E['attachments'][] = array('hesk_att_id' => $it['att_id'], 'name' => $name, 'owner' => $it['owner'], 'result' => 'adopted', 'reason' => null);
            $E['files']['done']++;
            tot('attachments', 'adopted');
            continue;
        }
        $r = api('POST', '/tickets/' . $tid . '/attachments', null, null, array('path' => $it['path'], 'name' => $name));
        $uploads++;
        $entry = array('hesk_att_id' => $it['att_id'], 'name' => $name, 'owner' => $it['owner'], 'result' => 'uploaded', 'reason' => null);
        if (ok2xx($r)) {
            state_write(array('kind' => 'attachment', 'hesk' => $it['att_id'], 't' => $T['id'], 'owner' => $it['owner'], 'id' => (string)$r['json']['id'], 'name' => $name));
            $E['files']['done']++;
            tot('attachments', 'uploaded');
        } else {
            $code = error_code($r);
            if ($r['status'] === 415 && $code === 'unsupported_type') {
                $entry['result'] = 'skipped';
                $entry['reason'] = 'unsupported_type ' . strtolower(pathinfo($name, PATHINFO_EXTENSION) ? '.' . pathinfo($name, PATHINFO_EXTENSION) : '(no extension)');
                tot('attachments', 'skipped');
            } elseif ($r['status'] === 413) {
                $entry['result'] = 'skipped';
                $entry['reason'] = 'too_large';
                tot('attachments', 'skipped');
            } elseif ($r['status'] === 415 || $r['status'] === 422) {
                $entry['result'] = 'rejected:' . ($code !== '' ? $code : 'http ' . $r['status']);
                tot('attachments', 'rejected');
            } else {
                $entry['result'] = 'failed';
                $entry['reason'] = error_message($r);
                tot('attachments', 'failed');
                err_entry($E, 'attachment', $r['status'], $code, error_message($r));
            }
        }
        $E['attachments'][] = $entry;
    }
    return $uploads;
}

function step_message_upload(array $T, array &$E, $tid, $fullText)
{
    global $ST;
    $key = $T['id'] . ':message';
    if (isset($ST['atts'][$key]) || $fullText === null) {
        return;
    }
    $tmp = tempnam(sys_get_temp_dir(), 'hesk');
    if ($tmp === false) {
        return;
    }
    file_put_contents($tmp, $fullText);
    $name = 'hesk-' . $T['trackid'] . '-message.txt';
    $r = api('POST', '/tickets/' . $tid . '/attachments', null, null, array('path' => $tmp, 'name' => $name));
    unlink($tmp);
    $entry = array('hesk_att_id' => null, 'name' => $name, 'owner' => 'message', 'result' => 'uploaded', 'reason' => null);
    if (ok2xx($r)) {
        state_write(array('kind' => 'attachment', 'hesk' => null, 't' => $T['id'], 'owner' => 'message', 'id' => (string)$r['json']['id'], 'name' => $name));
        tot('attachments', 'uploaded');
    } else {
        $entry['result'] = 'skipped';
        $entry['reason'] = error_code($r) !== '' ? error_code($r) : 'http ' . $r['status'];
        tot('attachments', 'skipped');
    }
    $E['attachments'][] = $entry;
}

function step_tags(array $T, array &$E, $tid)
{
    global $ST, $C;
    $names = array();
    if ($C['tag'] !== '') {
        $names[] = $C['tag'];
    }
    if ($T['archive']) {
        $names[] = 'hesk-archived';
    }
    foreach (array_unique($names) as $name) {
        if (isset($ST['tags'][$T['id']][$name])) {
            continue;
        }
        $r = api('POST', '/tickets/' . $tid . '/tags', array('name' => $name));
        if (ok2xx($r)) {
            state_write(array('kind' => 'tag', 't' => $T['id'], 'name' => $name));
        } else {
            err_entry($E, 'tag', $r['status'], error_code($r), error_message($r));
        }
    }
}

function step_final(array $T, array &$E, $tid, $rs)
{
    global $H;
    $ck = hesk_cat_key($H, $T['category']);
    $status = null;
    if (isset($rs['status'][(string)$T['status']])) {
        $status = $rs['status'][(string)$T['status']];
    }
    if ($status === null) {
        $status = $rs['fb_status'];
    }
    $statusId = $status !== null ? $status['status_id'] : null;
    $statusName = $status !== null ? $status['name'] : '';
    if (strtolower($statusName) === 'new') {
        $statusId = null;
    }
    $assign = null;
    if ($T['owner'] > 0 && isset($rs['owner'][(string)$T['owner']])) {
        $assign = $rs['owner'][(string)$T['owner']];
    }

    $full = array();
    if ($statusId !== null) {
        $full['status_id'] = $statusId;
    }
    if ($assign !== null) {
        $full['assignee_user_id'] = $assign;
    } else {
        $full['clear_assignee'] = true;
    }
    $r = api('PATCH', '/tickets/' . $tid, $full);
    $finalStatus = null;
    $finalAssignee = null;
    if (ok2xx($r)) {
        $finalStatus = $statusId;
        $finalAssignee = $assign;
    } else {
        err_entry($E, 'final', $r['status'], error_code($r), error_message($r));
        if ($statusId !== null) {
            $rs1 = api('PATCH', '/tickets/' . $tid, array('status_id' => $statusId));
            if (ok2xx($rs1)) {
                $finalStatus = $statusId;
            } else {
                err_entry($E, 'final.status', $rs1['status'], error_code($rs1), error_message($rs1));
            }
        }
        $second = $assign !== null ? array('assignee_user_id' => $assign) : array('clear_assignee' => true);
        $rs2 = api('PATCH', '/tickets/' . $tid, $second);
        if (ok2xx($rs2)) {
            $finalAssignee = $assign;
        } else {
            err_entry($E, 'final.assignee', $rs2['status'], error_code($rs2), error_message($rs2));
            if ($assign !== null) {
                $E['notes'][] = 'assignee_refused:unassigned';
                $rs3 = api('PATCH', '/tickets/' . $tid, array('clear_assignee' => true));
                if (!ok2xx($rs3)) {
                    err_entry($E, 'final.clear', $rs3['status'], error_code($rs3), error_message($rs3));
                }
            }
        }
    }
    $E['status'] = $finalStatus !== null ? $statusName : null;
    $E['assignee'] = $finalAssignee;
    state_write(array('kind' => 'final', 't' => $T['id'], 'status' => $finalStatus, 'assignee' => $finalAssignee));
}

function process_ticket(array $T, $seq, $total, $rs)
{
    global $C, $ST, $REP;
    $t0 = microtime(true);
    $E = new_entry($T);
    $E['group'] = ticket_group($T);
    $t = $T['id'];
    $inState = isset($ST['tickets'][$t]);
    // A `final` record without its `ticket` record (a hand-edited state file) is not complete: adopt by search.
    $complete = $inState && isset($ST['final'][$t]);
    $needed = false;

    // --attachments-only still reads the replies and notes: their `attachments` strings say who owns a file.
    $replies = hesk_replies_of($t);
    $notes = hesk_notes_of($t);
    $plan = attachment_plan($T, $replies, $notes);
    $req = requester_of($T);

    if ($complete && $C['attachments_only'] || $complete && $C['attachments']) {
        $E['result'] = 'skipped';
        $E['tracking_number'] = $ST['tickets'][$t]['tn'];
        $E['ghd_id'] = $ST['tickets'][$t]['id'];
        if ($C['dry']) {
            step_attachments($T, $E, $E['ghd_id'], $plan, true);
        } else {
            $uploads = step_attachments($T, $E, $E['ghd_id'], $plan, false);
            // A ticket that was imported without --attachments still needs the full text of a cut message.
            list(, $fullText) = ticket_description($T, $req, $plan, $rs);
            if ($fullText !== null) {
                step_message_upload($T, $E, $E['ghd_id'], $fullText);
            }
            $needed = $uploads > 0;
        }
    } elseif ($complete) {
        $E['result'] = 'skipped';
        $E['tracking_number'] = $ST['tickets'][$t]['tn'];
        $E['ghd_id'] = $ST['tickets'][$t]['id'];
        $E['notes'][] = 'already imported';
    } elseif ($C['attachments_only']) {
        $E['result'] = 'skipped';
        $E['notes'][] = $inState ? 'not finished; run without --attachments-only first' : 'not in state file (not imported)';
        if ($inState) {
            $E['tracking_number'] = $ST['tickets'][$t]['tn'];
            $E['ghd_id'] = $ST['tickets'][$t]['id'];
        }
    } elseif ($C['dry']) {
        if ($inState) {
            $E['result'] = 'skipped';
            $E['notes'][] = 'in state, a real run would finish it';
        } else {
            $E['result'] = 'would_create';
            $needed = true;
            tot('tickets', 'would_create');
        }
        $E['replies']['total'] = count($replies);
        $E['notes_count']['total'] = count($notes);
        if ($C['attachments']) {
            step_attachments($T, $E, null, $plan, true);
        }
        $desc = ticket_description($T, $req, $plan, $rs);
        if ($desc[2] > 0) {
            $E['notes'][] = 'truncated_message';
        }
        if ($C['verbose']) {
            create_ticket($T, $E, $plan, $rs);
        }
    } else {
        $needed = true;
        $tid = ticket_ids_state($t);
        if ($tid !== null) {
            $E['result'] = 'created';
            $E['notes'][] = 'resumed';
            $E['tracking_number'] = $ST['tickets'][$t]['tn'];
        } else {
            $hit = $C['no_remote'] || $C['offline'] ? null : remote_find($T['trackid']);
            if ($hit !== null) {
                $tid = $hit['id'];
                state_write(array('kind' => 'ticket', 'hesk' => $t, 'trackid' => $T['trackid'], 'id' => $tid, 'tn' => $hit['tn'], 'adopted' => true));
                adopt_replies($T, $tid);
                $E['result'] = 'adopted';
                $E['notes'][] = 'adopted';
                tot('tickets', 'adopted');
                $E['tracking_number'] = $hit['tn'];
            } else {
                $tid = create_ticket($T, $E, $plan, $rs);
                if ($tid === null) {
                    $E['result'] = 'failed';
                    tot('tickets', 'failed');
                    $REP['tickets'][] = finish_entry($E);
                    return $needed;
                }
                $E['result'] = 'created';
                tot('tickets', 'created');
            }
        }
        $E['ghd_id'] = $tid;
        if (!empty($E['_full_text']) || isset($E['_full_text'])) {
            $fullText = $E['_full_text'];
        } else {
            $fullText = null;
        }
        step_replies($T, array_merge($replies, $notes), $E, $tid, $plan, $req);
        step_history($T, $E, $tid);
        if ($C['attachments']) {
            if ($fullText !== null) {
                step_message_upload($T, $E, $tid, $fullText);
            }
            step_attachments($T, $E, $tid, $plan, false);
        }
        step_tags($T, $E, $tid);
        step_final($T, $E, $tid, $rs);
    }
    unset($E['_full_text']);
    if ($E['result'] === 'skipped') {
        tot('tickets', 'skipped');
    }

    $secs = microtime(true) - $t0;
    say(sprintf('[%' . strlen((string)$total) . 'd/%d] %s -> %s %s  replies %d/%d notes %d/%d files %d/%d status %s assignee %s  (%.1fs)',
        $seq, $total, $T['trackid'],
        $E['tracking_number'] !== null ? $E['tracking_number'] : '-',
        $E['result'],
        $E['replies']['done'], $E['replies']['total'],
        $E['notes_count']['done'], $E['notes_count']['total'],
        $E['files']['done'], $E['files']['total'],
        $E['status'] !== null ? $E['status'] : '-',
        $E['assignee'] !== null ? 'set' : 'none',
        $secs));
    $REP['tickets'][] = finish_entry($E);
    return $needed;
}

function finish_entry(array $E)
{
    unset($E['replies'], $E['notes_count'], $E['files'], $E['status'], $E['assignee']);
    return $E;
}

/* ------------------------------------------------------------------ main flow */

function report_new()
{
    return array(
        'started' => gmdate('Y-m-d\TH:i:s\Z'), 'finished' => null,
        'target' => array('url' => null, 'name' => null, 'version' => null),
        'hesk' => array('version' => null, 'db' => null, 'prefix' => null),
        'mode' => null,
        'totals' => array(
            'tickets' => array('created' => 0, 'adopted' => 0, 'skipped' => 0, 'failed' => 0, 'would_create' => 0),
            'replies' => array('created' => 0, 'adopted' => 0, 'failed' => 0),
            'notes' => array('created' => 0, 'adopted' => 0, 'failed' => 0),
            'attachments' => array('uploaded' => 0, 'adopted' => 0, 'skipped' => 0, 'failed' => 0, 'rejected' => 0),
        ),
        'tickets' => array(),
        'unmapped' => array('statuses' => array(), 'categories' => array(), 'users' => array(), 'priorities' => array(),
            'requesters_invalid_email' => array(), 'custom_fields' => array()),
        'tickets_with_attachments' => array(),
        'ccs_not_imported' => 0,
        /* Run-level notes, one counter each (not per ticket). */
        'run_notes' => array('guest_tickets_filed_without_link' => 0),
    );
}

function report_fill_unmapped(array $R, array $map)
{
    global $REP;
    foreach ($R['missing_status'] as $s) {
        $REP['unmapped']['statuses'][] = array('hesk' => $s['hesk'], 'name' => $s['name'], 'tickets' => $s['tickets']);
    }
    foreach ($R['missing_cat'] as $c) {
        $REP['unmapped']['categories'][] = array('hesk' => $c['hesk'], 'name' => $c['name'], 'tickets' => $c['tickets']);
    }
    foreach ($R['unmapped_owner'] as $u) {
        $REP['unmapped']['users'][] = $u;
    }
    foreach ($R['unmapped_prio'] as $p) {
        $REP['unmapped']['priorities'][] = array('hesk' => $p['hesk'], 'tickets' => $p['tickets']);
    }
    foreach ($R['custom'] as $col => $fid) {
        if ($fid === null) {
            $REP['unmapped']['custom_fields'][] = array('hesk' => $col);
        }
    }
}

function write_report()
{
    global $C, $REP, $H, $G;
    $REP['finished'] = gmdate('Y-m-d\TH:i:s\Z');
    $REP['target'] = array('url' => $C['target'], 'name' => isset($G['instance']) ? $G['instance'] : null,
        'version' => isset($G['version']) ? $G['version'] : null);
    $REP['hesk'] = array('version' => $C['hesk_version'], 'db' => hesk_db_id(), 'prefix' => $C['pfix']);
    $REP['mode'] = $C['mode'];
    $with = array();
    foreach ($REP['tickets'] as $E) {
        if ($E['attachments']) {
            $with[] = $E['trackid'];
        }
    }
    $REP['tickets_with_attachments'] = $with;
    $s = scrub(json_encode($REP, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_INVALID_UTF8_SUBSTITUTE));
    if (file_put_contents($C['report'], $s . "\n") === false) {
        err_msg('cannot write the report to ' . $C['report']);
    } else {
        say('Report: ' . $C['report']);
    }
}

function preflight_map_and_refusal()
{
    global $C, $G, $H, $RS, $REP;
    if ($C['attachments_only']) {
        $RS = map_resolve(array(), false);
        return;
    }
    $dry = $C['dry'];
    $exists = is_file($C['map']);
    $old = array();
    if ($exists) {
        $old = json_decode((string)file_get_contents($C['map']), true);
        if (!is_array($old)) {
            stop(EX_USAGE, 'the map file is not valid JSON: ' . $C['map']);
        }
        if (isset($old['target']) && $old['target'] !== $C['target']) {
            stop(EX_USAGE, 'the map file was made for ' . $old['target'] . ', not ' . $C['target']);
        }
    }
    if ($dry) {
        $map = map_build($old);
        write_json_file($C['map'], $map);
        say('Map written: ' . $C['map']);
        $map = json_decode(jenc($map), true);
    } elseif ($exists) {
        $map = $old;
        say('Map read: ' . $C['map']);
    } else {
        $map = map_build(array());
        $map = json_decode(jenc($map), true);
        warn_msg('no map file at ' . $C['map'] . '; using the automatic matches only');
    }
    $RS = map_resolve($map, !$dry);
    report_fill_unmapped($RS, $map);
    summarize_map($RS, $H);
    // A fallback covers every unmatched category (or status): only what has no target AND no fallback refuses.
    $refuseCat = $RS['fb_cat'] === null ? $RS['missing_cat'] : array();
    $refuseStatus = $RS['fb_status'] === null ? $RS['missing_status'] : array();
    if (!$dry && (!empty($refuseCat) || !empty($refuseStatus))) {
        $lines = array();
        foreach ($refuseCat as $c) {
            $lines[] = 'category "' . $c['name'] . '" (' . $c['tickets'] . ' tickets)';
        }
        foreach ($refuseStatus as $s) {
            $lines[] = 'status "' . $s['name'] . '" (' . $s['tickets'] . ' tickets)';
        }
        stop(EX_REFUSED, 'no target for: ' . implode('; ', $lines) . '. Fix ' . $C['map'] . ' or set --fallback-category / --fallback-status.');
    }
    if (!$dry && !$C['yes']) {
        stop(EX_REFUSED, 'Refusing to write to ' . $G['instance'] . ' at ' . $C['url'] . ' without --yes.');
    }
}

function summarize_map(array $RS, array $H)
{
    $n = count($H['sel']);
    say('Selected ' . $n . ' tickets. Categories without a target: ' . count($RS['missing_cat'])
        . '. Statuses without a target: ' . count($RS['missing_status'])
        . '. Owners without an account: ' . count($RS['unmapped_owner']) . '.');
}

function run_import()
{
    global $C, $ST, $H, $RS;
    $order = import_order($H['sel']);
    $seq = 0;
    $total = count($order);
    $worked = 0;
    $guestLeft = 0;
    foreach ($order as $T) {
        if (empty($ST['final'][$T['id']]) && in_array(ticket_group($T), array('open_guest', 'closed_guest'), true)) {
            $guestLeft++;
        }
    }
    foreach ($order as $T) {
        $seq++;
        if ($C['limit'] > 0 && $worked >= $C['limit']) {
            break;
        }
        $onGuest = empty($ST['final'][$T['id']]) && in_array(ticket_group($T), array('open_guest', 'closed_guest'), true);
        if (process_ticket($T, $seq, $total, $RS)) {
            $worked++;
        }
        if ($onGuest) {
            $guestLeft--;
            if ($C['mode'] === 'real') {
                say('  guest-path tickets left in this run: ' . $guestLeft . ' (about ' . sprintf('%.1f', $guestLeft / 40) . ' h at 40 per hour)');
            }
        }
    }
}

function run()
{
    global $C, $ST, $H, $G, $RS, $REP;
    $G = array('instance' => '(offline)', 'version' => null, 'key_user' => null, 'guest_enabled' => false,
        'email_on' => null, 'attach_max' => 0, 'users' => array(), 'cats' => array(), 'statuses' => array(),
        'active_by_email' => array(), 'staff_by_email' => array(), 'user_ids' => array());
    $REP['target'] = array('url' => $C['target'], 'name' => null, 'version' => null);

    if (!$C['offline']) {
        ghd_preflight_site_me();
    } elseif ($C['offline_reference'] !== null) {
        load_offline_reference($C['offline_reference']);
    }
    hesk_connect_and_load();
    if (!$C['offline']) {
        ghd_preflight_rest();
    }
    state_setup();

    /* The map decides the groups, so it is resolved first. */
    preflight_map_and_refusal();
    if ($C['attachments_only'] && !$C['yes'] && $C['mode'] === 'real') {
        stop(EX_REFUSED, 'Refusing to write to ' . $G['instance'] . ' at ' . $C['url'] . ' without --yes.');
    }
    print_path_summary();

    /* Guest submission is needed for tickets on the guest path. */
    $needsGuest = false;
    if (!$C['attachments_only']) {
        foreach ($H['sel'] as $T) {
            if (empty($ST['final'][$T['id']]) && in_array(ticket_group($T), array('open_guest', 'closed_guest'), true)) {
                $needsGuest = true;
                break;
            }
        }
    }
    /* With email off GHD files the guest ticket with no link, whatever the switch says (#858): no refusal then.
     * With email on, or when email cannot be read, the switch must be on, as before. */
    if ($needsGuest && !$C['offline'] && empty($G['guest_enabled']) && $G['email_on'] !== false) {
        stop(EX_REFUSED, 'some requesters have no account and the ticket goes on the guest path, but guest submission is off in Go Help Desk and email is on (or could not be read). Turn email off for the import (README section 2, step 6), turn guest submission on, or use --no-account self.');
    }

    /* Only now, after every refusal: a refused run must not leave a header that ties the file to this target. */
    if ($C['mode'] === 'real') {
        state_write_header();
    }
    run_import();

    $REP['ccs_not_imported'] = 0;
    foreach ($H['sel'] as $T) {
        $REP['ccs_not_imported'] += count(requester_of($T)['ccs']);
    }
    return EX_OK;
}

/*
 * Counts the tickets still to import by requester path. The guest path (reporter_email
 * for an address with no account) spends one of 40 on-behalf units per hour (not configurable).
 */
function print_path_summary()
{
    global $C, $ST, $H, $REP;
    if ($C['attachments_only']) {
        return;
    }
    $n = array('account' => 0, 'closed_importer' => 0, 'open_guest' => 0, 'closed_guest' => 0, 'self' => 0, 'none' => 0);
    foreach ($H['sel'] as $T) {
        if (isset($ST['final'][$T['id']])) {
            continue;
        }
        $n[ticket_group($T)]++;
    }
    $hours = round($n['open_guest'] / 40, 1);
    $REP['guest_path'] = array(
        'account' => $n['account'],
        'closed_under_importer' => $n['closed_importer'],
        'open_guest' => $n['open_guest'],
        'closed_guest' => $n['closed_guest'],
        'no_address_or_self' => $n['none'] + $n['self'],
        'hours_at_40_per_hour' => $hours,
    );
    say('Account (reporter_user_id, no rate limit): ' . $n['account']);
    say('Closed under the importer, no account (filed for the import account, no rate limit): ' . $n['closed_importer']);
    say('Open, no account (guest path, reporter_email, 40 per hour): ' . $n['open_guest']);
    say('Guest path estimate: ' . $n['open_guest'] . ' open tickets at 40 per hour, about ' . $hours . ' hours.');
    if ($n['closed_guest'] > 0) {
        say('Closed, no account, on the guest path (--closed-requester guest): ' . $n['closed_guest']
            . ' tickets, about ' . round($n['closed_guest'] / 40, 1) . ' more hours (not in the estimate above).');
    }
    if ($n['none'] + $n['self'] > 0) {
        say('No usable address, or --no-account self (filed for the import account): ' . ($n['none'] + $n['self']));
    }
}

function ghd_preflight_site_me()
{
    global $G;
    ghd_preflight_partial_site();
}

function ghd_preflight_partial_site()
{
    ghd_preflight_step12();
}

function ghd_preflight_rest()
{
    ghd_preflight_step34();
}

/* Pre-flight steps 1 and 2 are in ghd_preflight(); the helpers below split it so the HESK read sits between. */
function ghd_preflight_step12()
{
    ghd_preflight_split(true);
}

function ghd_preflight_step34()
{
    ghd_preflight_split(false);
}

function ghd_preflight_split($first)
{
    global $C, $G;
    if ($first) {
        $r = api('GET', '/site');
        if (!ok2xx($r) || !is_array($r['json']) || !isset($r['json']['version'])) {
            stop(EX_REFUSED, 'the target is not a Go Help Desk instance (GET /api/v1/site did not answer with a version)');
        }
        $site = $r['json'];
        $G['instance'] = isset($site['name']) ? (string)$site['name'] : '';
        $G['version'] = (string)$site['version'];
        $G['guest_enabled'] = !empty($site['guest_submission_enabled']);
        say('Target: ' . $G['instance'] . ' (Go Help Desk ' . $G['version'] . ') at ' . $C['url']);
        $me = need_ok(api('GET', '/me'), 'reading the key owner (GET /me)');
        $G['key_user'] = isset($me['id']) ? (string)$me['id'] : '';
        $G['key_role'] = isset($me['role']) ? (string)$me['role'] : '';
        $G['attach_max'] = isset($me['attachment_max_bytes']) ? (int)$me['attachment_max_bytes'] : 0;
        say('Acting as: ' . (isset($me['display_name']) ? $me['display_name'] : '') . ' ' . (isset($me['email']) ? $me['email'] : '') . ' (role ' . $G['key_role'] . ')');
        if ($G['key_role'] !== 'admin') {
            stop(EX_REFUSED, 'the key must belong to an administrator (the key owner is role "' . $G['key_role'] . '")');
        }
        return;
    }
    ghd_preflight_rest_checks();
}

function ghd_preflight_rest_checks()
{
    global $C, $G;
    $statuses = need_ok(api('GET', '/statuses'), 'listing statuses');
    $G['statuses'] = array();
    foreach ($statuses as $s) {
        $G['statuses'][] = array('id' => (string)$s['id'], 'name' => (string)$s['name'], 'active' => !empty($s['active']));
    }
    $G['cats'] = array();
    foreach (need_ok(api('GET', '/categories'), 'listing categories') as $cat) {
        $node = array('id' => (string)$cat['id'], 'name' => (string)$cat['name'], 'active' => !empty($cat['active']), 'types' => array());
        foreach (need_ok(api('GET', '/categories/' . $cat['id'] . '/types'), 'listing types') as $ty) {
            $tnode = array('id' => (string)$ty['id'], 'name' => (string)$ty['name'], 'active' => !empty($ty['active']), 'items' => array());
            foreach (need_ok(api('GET', '/categories/' . $cat['id'] . '/types/' . $ty['id'] . '/items'), 'listing items') as $it) {
                $tnode['items'][] = array('id' => (string)$it['id'], 'name' => (string)$it['name'], 'active' => !empty($it['active']));
            }
            $node['types'][] = $tnode;
        }
        $G['cats'][] = $node;
    }
    $G['users'] = ghd_all_users();
    need_ok(api('GET', '/staff'), 'listing staff');
    index_users();
    $sec = api('GET', '/admin/security-warnings');
    if (ok2xx($sec)) {
        $G['email_on'] = !empty($sec['json']['email']['enabled']);
        if (!empty($sec['json']['email']['enabled'])) {
            if (empty($C['allow_email'])) {
                stop(EX_REFUSED, 'email is on in Go Help Desk (SMTP is set). Every imported ticket would mail its requester. Unset SMTP for the import (README step 2), or pass --allow-email.');
            }
            warn_msg('email is on in Go Help Desk; --allow-email was given, so requesters will be mailed');
        }
    } else {
        $G['email_on'] = null;
        if (empty($C['allow_email'])) {
            stop(EX_REFUSED, 'cannot read the email settings of Go Help Desk (' . error_message($sec) . '). The importer will not guess: every imported ticket could mail its requester. Fix the error and run again, or pass --allow-email if you have checked yourself that email is off.');
        }
        warn_msg('cannot read email settings (' . error_message($sec) . '); --allow-email was given, so the importer goes on without knowing whether email is on');
    }
    $hooks = api('GET', '/admin/webhooks');
    if (ok2xx($hooks) && is_array($hooks['json'])) {
        foreach ($hooks['json'] as $h) {
            if (!empty($h['enabled'])) {
                warn_msg('webhook ' . (isset($h['id']) ? $h['id'] : '?') . ' is enabled; disable it for the import (README step 2)');
            }
        }
    } else {
        warn_msg('cannot read webhooks (' . error_message($hooks) . ')');
    }
}

function main(array $argv)
{
    global $C, $REP, $G;
    $code = EX_OK;
    try {
        $o = parse_cli($argv);
        if (!empty($o['help'])) {
            echo help_text() . "\n";
            return EX_OK;
        }
        if (!empty($o['version'])) {
            echo 'hesk-import ' . IMPORT_VERSION . "\n";
            return EX_OK;
        }
        $C = build_config($o);
        $REP = report_new();
        $started = microtime(true);
        try {
            $code = run();
        } catch (ImportExit $e) {
            err_msg($e->getMessage());
            $code = $e->exitCode;
        }
        if ($code === EX_OK && report_has_failures()) {
            $code = EX_FAILED;
        }
        $REP['elapsed_s'] = round(microtime(true) - $started, 1);
        totals_line();
        write_report();
        return $code;
    } catch (ImportExit $e) {
        err_msg($e->getMessage());
        if (isset($C) && isset($REP)) {
            write_report();
        }
        return $e->exitCode;
    } catch (Throwable $t) {
        err_msg('internal error: ' . $t->getMessage() . ' at ' . basename($t->getFile()) . ':' . $t->getLine());
        if (isset($C) && isset($REP)) {
            write_report();
        }
        return EX_BUG;
    }
}

function report_has_failures()
{
    global $REP;
    foreach ($REP['totals'] as $group) {
        if (!empty($group['failed'])) {
            return true;
        }
    }
    return false;
}

function totals_line()
{
    global $REP;
    $t = $REP['totals'];
    if ($REP['run_notes']['guest_tickets_filed_without_link'] > 0) {
        say('Guest tickets filed without a link (email off, expected): ' . $REP['run_notes']['guest_tickets_filed_without_link']);
    }
    say('Totals: tickets created ' . $t['tickets']['created'] . ', adopted ' . $t['tickets']['adopted']
        . ', skipped ' . $t['tickets']['skipped'] . ', failed ' . $t['tickets']['failed']
        . (isset($t['tickets']['would_create']) && $t['tickets']['would_create'] > 0 ? ', would create ' . $t['tickets']['would_create'] : '')
        . '; replies created ' . $t['replies']['created'] . ' failed ' . $t['replies']['failed']
        . '; notes created ' . $t['notes']['created'] . ' failed ' . $t['notes']['failed']
        . '; files uploaded ' . $t['attachments']['uploaded'] . ' adopted ' . $t['attachments']['adopted']
        . ' skipped ' . $t['attachments']['skipped'] . ' rejected ' . $t['attachments']['rejected']
        . ' failed ' . $t['attachments']['failed'] . '.');
}

exit(main($argv));
