<?php
/*
 * Test server for the back-off check (run-e2e.sh, step E). Run it with
 *   MOCK_UPSTREAM=http://app:8080 php -S 0.0.0.0:8099 mock-ghd.php
 * It forwards every request to a real Go Help Desk, except that it injects faults on POST /api/v1/tickets,
 * in this order (a counter in MOCK_STATE, default /tmp/mock-state):
 *   call 1  429 rate_limited, Retry-After: 2        (not forwarded)
 *   call 2  503 unavailable,  Retry-After: 1        (not forwarded)
 *   call 3  500                                     (not forwarded)
 *   call 4  forwarded: the real 201
 *   call 5  forwarded (the server COMMITS the ticket) but the client gets 502: a lost answer
 *   call 6  forwarded again with the same Idempotency-Key: the real server replays the ticket
 *   later   forwarded
 * A 429 from the real server on POST /api/v1/tickets is not passed on: the mock waits and asks again (see forward()).
 * Every request is appended to MOCK_LOG (default /tmp/mock.log) as: counter method path Idempotency-Key -> answer.
 * (Call 5 shows the real server's answer too: "upstream 201, client gets 502".)
 */
$upstream = rtrim((string)getenv('MOCK_UPSTREAM'), '/');
$stateFile = getenv('MOCK_STATE') ?: '/tmp/mock-state';
$logFile = getenv('MOCK_LOG') ?: '/tmp/mock.log';
$method = $_SERVER['REQUEST_METHOD'];
$uri = $_SERVER['REQUEST_URI'];
$idem = isset($_SERVER['HTTP_IDEMPOTENCY_KEY']) ? $_SERVER['HTTP_IDEMPOTENCY_KEY'] : '-';
$body = file_get_contents('php://input');

function logline($s)
{
    global $logFile;
    file_put_contents($logFile, $s . "\n", FILE_APPEND | LOCK_EX);
}

function fault($status, $code, $retryAfter)
{
    http_response_code($status);
    header('Content-Type: application/json');
    if ($retryAfter !== null) {
        header('Retry-After: ' . $retryAfter);
    }
    echo json_encode(array('error' => array('code' => $code, 'message' => 'injected ' . $status)));
}

$n = 0;
if ($method === 'POST' && $uri === '/api/v1/tickets') {
    $fh = fopen($stateFile, 'c+');
    flock($fh, LOCK_EX);
    $n = (int)stream_get_contents($fh) + 1;
    ftruncate($fh, 0);
    rewind($fh);
    fwrite($fh, (string)$n);
    fclose($fh);
    if ($n === 1) {
        logline("$n $method $uri $idem -> 429 Retry-After 2");
        fault(429, 'rate_limited', 2);
        return;
    }
    if ($n === 2) {
        logline("$n $method $uri $idem -> 503 Retry-After 1");
        fault(503, 'unavailable', 1);
        return;
    }
    if ($n === 3) {
        logline("$n $method $uri $idem -> 500");
        fault(500, 'internal', null);
        return;
    }
}

$hdrs = array();
foreach (array('HTTP_AUTHORIZATION' => 'Authorization', 'CONTENT_TYPE' => 'Content-Type', 'HTTP_IDEMPOTENCY_KEY' => 'Idempotency-Key', 'HTTP_ACCEPT' => 'Accept') as $k => $name) {
    if (isset($_SERVER[$k]) && $_SERVER[$k] !== '') {
        $hdrs[] = $name . ': ' . $_SERVER[$k];
    }
}
/*
 * Forward to the real server. On POST /api/v1/tickets a 429 from the real server (its per-account write budget,
 * ACTOR_RATE_LIMIT_PER_MINUTE, which the steps before E may have used up) is NOT passed on: the faults of this
 * file are the only ones step E counts. A leaked 429 on call 5 would mean the real server did not commit the ticket
 * (so the "lost answer" would lose nothing and the retry would not replay), and on call 4 or 6 it would add an
 * attempt. So the mock waits Retry-After and asks again, up to 90 s (the importer is run with --timeout 120).
 */
function forward($upstream, $method, $uri, array $hdrs, $body, array &$out)
{
    $ch = curl_init($upstream . $uri);
    curl_setopt($ch, CURLOPT_CUSTOMREQUEST, $method);
    curl_setopt($ch, CURLOPT_HTTPHEADER, $hdrs);
    curl_setopt($ch, CURLOPT_RETURNTRANSFER, true);
    if ($body !== '') {
        curl_setopt($ch, CURLOPT_POSTFIELDS, $body);
    }
    $out = array();
    curl_setopt($ch, CURLOPT_HEADERFUNCTION, function ($h, $line) use (&$out) {
        $p = strpos($line, ':');
        if ($p !== false) {
            $out[strtolower(trim(substr($line, 0, $p)))] = trim(substr($line, $p + 1));
        }
        return strlen($line);
    });
    $raw = curl_exec($ch);
    $status = (int)curl_getinfo($ch, CURLINFO_HTTP_CODE);
    curl_close($ch);
    return array($status, $raw);
}

$out = array();
$waited = 0;
for (;;) {
    list($status, $raw) = forward($upstream, $method, $uri, $hdrs, $body, $out);
    if ($status !== 429 || $n === 0) {
        break;
    }
    $secs = isset($out['retry-after']) && ctype_digit($out['retry-after']) ? (int)$out['retry-after'] : 5;
    if ($waited + $secs > 90) {
        break;
    }
    // Not in the "counter method path key -> answer" shape: step E counts those lines, one per call the importer made.
    logline("$n upstream 429 Retry-After $secs, the mock waits and asks again ($method $uri)");
    sleep($secs);
    $waited += $secs;
}

if ($n === 5) {
    logline("$n $method $uri $idem -> upstream $status, client gets 502 (lost answer)");
    fault(502, 'bad_gateway', null);
    return;
}
$replayed = isset($out['idempotent-replayed']) ? ' Idempotent-Replayed: ' . $out['idempotent-replayed'] : '';
if ($n > 0) {
    logline("$n $method $uri $idem -> $status$replayed");
} elseif ($method !== 'GET') {
    logline("- $method $uri $idem -> $status$replayed");
}
http_response_code($status);
foreach (array('content-type' => 'Content-Type', 'retry-after' => 'Retry-After', 'idempotent-replayed' => 'Idempotent-Replayed') as $k => $name) {
    if (isset($out[$k])) {
        header($name . ': ' . $out[$k]);
    }
}
echo (string)$raw;
