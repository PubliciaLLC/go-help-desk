<?php
/*
 * A stand-in for Go Help Desk, for run-step-e.sh: step E of run-e2e.sh (back-off through mock-ghd.php) needs only an
 * upstream that answers like the real one for what the importer calls, so it can run alone and many times without
 * Postgres and the app. Run it with
 *   FAKE_DIR=/work/fake FAKE_LIMIT=300 FAKE_WINDOW=60 php -S 0.0.0.0:8080 fake-ghd.php
 * It is not a model of GHD. It keeps only what step E depends on:
 *   - the per-account write budget (middleware.ActorLimit): every non-GET with a valid key counts, a refused one too,
 *     in a fixed window opened by the first attempt. FAKE_LIMIT per FAKE_WINDOW seconds, 0 = off. Over the limit:
 *     429 rate_limited with Retry-After = whole seconds left in the window, rounded up (as the real one).
 *   - Idempotency-Key on POST /tickets: the first request with a key creates the ticket (201); the same key with
 *     the same body answers the same ticket with `Idempotent-Replayed: true`.
 *   - the reference data in ghd-reference.json (users, statuses, categories).
 * Test hooks (not part of the API): GET /__fake/preload?n=K  sets the open window to K attempts spent, opened now;
 * GET /__fake/stats  prints {"spent":N,"window_left":S,"tickets":T}.
 * Every write is appended to FAKE_DIR/fake.log: time, method, path, Idempotency-Key, answer.
 */
$dir = getenv('FAKE_DIR') ?: '/tmp/fake-ghd';
$limit = (int)(getenv('FAKE_LIMIT') !== false ? getenv('FAKE_LIMIT') : 300);
$window = (int)(getenv('FAKE_WINDOW') ?: 60);
$goodKey = getenv('FAKE_KEY') ?: 'GHD_1111111111111111111111111111111111111111';
@mkdir($dir, 0777, true);
$method = $_SERVER['REQUEST_METHOD'];
$uri = $_SERVER['REQUEST_URI'];
$path = parse_url($uri, PHP_URL_PATH);
$query = array();
parse_str((string)parse_url($uri, PHP_URL_QUERY), $query);
$body = file_get_contents('php://input');
$idem = isset($_SERVER['HTTP_IDEMPOTENCY_KEY']) ? $_SERVER['HTTP_IDEMPOTENCY_KEY'] : '-';

function out($status, $data, array $headers = array())
{
    http_response_code($status);
    header('Content-Type: application/json');
    foreach ($headers as $k => $v) {
        header($k . ': ' . $v);
    }
    echo json_encode($data);
    return true;
}

function err($status, $code, $msg, array $headers = array())
{
    return out($status, array('error' => array('code' => $code, 'message' => $msg)), $headers);
}

/* One locked read-modify-write of a JSON state file. */
function with_state($file, callable $f)
{
    $fh = fopen($file, 'c+');
    flock($fh, LOCK_EX);
    $d = json_decode((string)stream_get_contents($fh), true);
    if (!is_array($d)) {
        $d = array();
    }
    $res = $f($d);
    ftruncate($fh, 0);
    rewind($fh);
    fwrite($fh, json_encode($d));
    fclose($fh);
    return $res;
}

function logw($s)
{
    global $dir;
    file_put_contents($dir . '/fake.log', sprintf("%.3f %s\n", microtime(true), $s), FILE_APPEND | LOCK_EX);
}

if (strpos($path, '/__fake/') === 0) {
    if ($path === '/__fake/preload') {
        $n = (int)(isset($query['n']) ? $query['n'] : 0);
        with_state($dir . '/limit.json', function (&$d) use ($n, $window) {
            $d = array('count' => $n, 'end' => microtime(true) + $window);
        });
        return out(200, array('spent' => $n));
    }
    $left = 0;
    $spent = 0;
    with_state($dir . '/limit.json', function (&$d) use (&$left, &$spent) {
        if (isset($d['end']) && $d['end'] > microtime(true)) {
            $spent = $d['count'];
            $left = round($d['end'] - microtime(true), 1);
        }
    });
    $t = 0;
    with_state($dir . '/tickets.json', function (&$d) use (&$t) {
        $t = isset($d['t']) ? count($d['t']) : 0;
    });
    return out(200, array('spent' => $spent, 'window_left' => $left, 'tickets' => $t));
}

$auth = isset($_SERVER['HTTP_AUTHORIZATION']) ? $_SERVER['HTTP_AUTHORIZATION'] : '';
if ($path !== '/api/v1/site' && $auth !== 'ApiKey ' . $goodKey) {
    return err(401, 'unauthorized', 'invalid API key');
}

/* The budget: every write of a signed-in caller, before the handler runs. */
if ($method !== 'GET' && $limit > 0) {
    $wait = 0;
    with_state($dir . '/limit.json', function (&$d) use ($window, $limit, &$wait) {
        $now = microtime(true);
        if (!isset($d['end']) || $d['end'] <= $now) {
            $d = array('count' => 0, 'end' => $now + $window);
        }
        $d['count']++;
        if ($d['count'] > $limit) {
            $wait = max(1, (int)ceil($d['end'] - $now));
        }
    });
    if ($wait > 0) {
        logw("$method $path $idem -> 429 Retry-After $wait");
        return err(429, 'rate_limited', 'too many attempts; please wait and try again', array('Retry-After' => $wait));
    }
}

$ref = json_decode((string)file_get_contents(__DIR__ . '/ghd-reference.json'), true);
$j = json_decode($body, true);

if ($method === 'GET') {
    if ($path === '/api/v1/site') {
        return out(200, array('name' => 'Fake Help Desk', 'version' => '1.3.0-fake', 'guest_submission_enabled' => false));
    }
    if ($path === '/api/v1/me') {
        return out(200, array('id' => '6f1c2a10-0000-4000-8000-0000000000ff', 'role' => 'admin', 'display_name' => 'HESK Import',
            'email' => 'import@t.test', 'attachment_max_bytes' => 10485760));
    }
    if ($path === '/api/v1/statuses') {
        return out(200, $ref['statuses']);
    }
    if ($path === '/api/v1/categories') {
        $cats = array();
        foreach ($ref['categories'] as $c) {
            $cats[] = array('id' => $c['id'], 'name' => $c['name'], 'active' => true);
        }
        return out(200, $cats);
    }
    if (preg_match('#^/api/v1/categories/([^/]+)/types$#', $path, $m)) {
        foreach ($ref['categories'] as $c) {
            if ($c['id'] === $m[1]) {
                $ts = array();
                foreach ($c['types'] as $t) {
                    $ts[] = array('id' => $t['id'], 'name' => $t['name'], 'active' => true);
                }
                return out(200, $ts);
            }
        }
        return out(200, array());
    }
    if (preg_match('#^/api/v1/categories/[^/]+/types/[^/]+/items$#', $path)) {
        return out(200, array());
    }
    if ($path === '/api/v1/staff' || $path === '/api/v1/admin/webhooks') {
        return out(200, array());
    }
    if ($path === '/api/v1/admin/users') {
        return out(200, (isset($query['page']) ? (int)$query['page'] : 1) === 1 ? $ref['users'] : array());
    }
    if ($path === '/api/v1/admin/security-warnings') {
        return out(200, array('email' => array('enabled' => false)));
    }
    if ($path === '/api/v1/tickets') {
        $items = array();
        with_state($dir . '/tickets.json', function (&$d) use ($query, &$items) {
            $q = isset($query['q']) ? $query['q'] : '';
            foreach (isset($d['t']) ? $d['t'] : array() as $id => $t) {
                if ($q !== '' && strpos($t['description'], $q) !== false) {
                    $items[] = array('id' => $id, 'tracking_number' => $t['tn']);
                }
            }
        });
        return out(200, $items);
    }
    if (preg_match('#^/api/v1/tickets/([^/]+)$#', $path, $m)) {
        $t = null;
        with_state($dir . '/tickets.json', function (&$d) use ($m, &$t) {
            $t = isset($d['t'][$m[1]]) ? $d['t'][$m[1]] : null;
        });
        return $t === null ? err(404, 'not_found', 'ticket not found') : out(200, array('id' => $m[1], 'tracking_number' => $t['tn'], 'description' => $t['description']));
    }
    if (preg_match('#^/api/v1/tickets/[^/]+/(replies|attachments)$#', $path)) {
        return out(200, array());
    }
    return err(404, 'not_found', 'no such route in the fake: GET ' . $path);
}

if ($method === 'POST' && $path === '/api/v1/tickets') {
    $res = null;
    with_state($dir . '/tickets.json', function (&$d) use ($idem, $body, &$res) {
        $hash = sha1($body);
        if ($idem !== '-' && isset($d['k'][$idem])) {
            $res = $d['k'][$idem]['hash'] === $hash ? array(201, $d['k'][$idem]['id'], true) : array(422, null, false);
            return;
        }
        $n = isset($d['t']) ? count($d['t']) + 1 : 1;
        $id = sprintf('7a000000-0000-4000-8000-%012d', $n);
        $d['t'][$id] = array('tn' => sprintf('FAKE-%04d', $n), 'description' => (string)json_decode($body, true)['description']);
        if ($idem !== '-') {
            $d['k'][$idem] = array('hash' => $hash, 'id' => $id);
        }
        $res = array(201, $id, false);
    });
    if ($res[1] === null) {
        logw("POST $path $idem -> 422");
        return err(422, 'idempotency_key_reused', 'the key was used for another request');
    }
    logw("POST $path $idem -> 201" . ($res[2] ? ' replayed' : ''));
    $tn = '';
    with_state($dir . '/tickets.json', function (&$d) use ($res, &$tn) {
        $tn = $d['t'][$res[1]]['tn'];
    });
    return out(201, array('id' => $res[1], 'tracking_number' => $tn, 'warnings' => array()), $res[2] ? array('Idempotent-Replayed' => 'true') : array());
}

if ($method === 'POST' && preg_match('#^/api/v1/tickets/[^/]+/(replies|tags|attachments)$#', $path)) {
    logw("POST $path $idem -> 201");
    return out(201, array('id' => sha1($path . $body . microtime(true))));
}
if ($method === 'PATCH' && preg_match('#^/api/v1/tickets/[^/]+$#', $path)) {
    logw("PATCH $path $idem -> 200");
    return out(200, array('id' => 'x'));
}
return err(404, 'not_found', 'no such route in the fake: ' . $method . ' ' . $path);
