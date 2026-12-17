<?php
/*
 * Helper for run-e2e.sh. Talks to a live Go Help Desk, so it runs in a PHP container on the same docker network.
 * PHP 7.4 and later, ext curl. Not part of the importer.
 *
 *   php e2e-tool.php setup  BASE_URL WORKDIR   first-run setup, objects the fixtures need, the API key (WORKDIR/key)
 *   php e2e-tool.php edit-map MAPFILE          the edits an operator makes after the dry run
 *   php e2e-tool.php check-map MAPFILE auto|edited   what the dry run wrote, before and after the manual edits
 *   php e2e-tool.php count  BASE_URL KEYFILE   prints the number of tickets (all scopes, closed too)
 *   php e2e-tool.php verify-b BASE_URL KEYFILE [--examples]   checks the first real run, and prints three examples
 *   php e2e-tool.php verify-batch BASE_URL KEYFILE N          N batch tickets, 3 replies each, no duplicates
 *   php e2e-tool.php verify-att BASE_URL KEYFILE              the attachments of T7, T6 and BOF-0003
 *   php e2e-tool.php replies BASE_URL KEYFILE TRACKID         prints the number of replies of one HESK ticket
 *
 * verify-* print "ok: ..." or "FAIL: ..." per check and exit 1 if any check failed.
 */

$FAILS = 0;

function ck($label, $cond, $detail = '')
{
    global $FAILS;
    if ($cond) {
        echo "ok: $label\n";
    } else {
        $FAILS++;
        echo "FAIL: $label" . ($detail !== '' ? " ($detail)" : '') . "\n";
    }
}

/* One request. $auth is "ApiKey ..." or null; $jar is a cookie file or null. Returns array(status, json, headers). */
function call($method, $url, $auth, $body = null, $jar = null)
{
    $ch = curl_init($url);
    $h = array('Accept: application/json');
    if ($auth !== null) {
        $h[] = 'Authorization: ' . $auth;
    }
    if ($body !== null) {
        $h[] = 'Content-Type: application/json';
        curl_setopt($ch, CURLOPT_POSTFIELDS, json_encode($body, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES));
    }
    curl_setopt($ch, CURLOPT_CUSTOMREQUEST, $method);
    curl_setopt($ch, CURLOPT_HTTPHEADER, $h);
    curl_setopt($ch, CURLOPT_RETURNTRANSFER, true);
    curl_setopt($ch, CURLOPT_TIMEOUT, 60);
    if ($jar !== null) {
        curl_setopt($ch, CURLOPT_COOKIEJAR, $jar);
        curl_setopt($ch, CURLOPT_COOKIEFILE, $jar);
    }
    $raw = curl_exec($ch);
    $status = (int)curl_getinfo($ch, CURLINFO_HTTP_CODE);
    curl_close($ch);
    return array($status, json_decode((string)$raw, true), (string)$raw);
}

function must($what, array $r, $okCodes = array(200, 201, 204))
{
    if (!in_array($r[0], $okCodes, true)) {
        fwrite(STDERR, "setup failed at $what: HTTP {$r[0]} {$r[2]}\n");
        exit(2);
    }
    return $r[1];
}

function cmd_setup($base, $work)
{
    $api = $base . '/api/v1';
    $jar = $work . '/jar';
    $pw = 'E2e-Passw0rd-long-enough!';
    must('setup', call('POST', "$api/setup", null, array('email' => 'import@t.test', 'display_name' => 'HESK Import', 'password' => $pw)));
    must('login', call('POST', "$api/auth/local/login", null, array('email' => 'import@t.test', 'password' => $pw), $jar));
    // Needs SMTP to be configured at this moment: GHD refuses to turn guest submission on while email is off.
    must('guest submission', call('PATCH', "$api/admin/settings", null, array('guest_submission_enabled' => true), $jar));
    $hw = must('category Hardware', call('POST', "$api/admin/categories", null, array('name' => 'Hardware'), $jar));
    must('type Printers', call('POST', "$api/admin/categories/{$hw['id']}/types", null, array('name' => 'Printers'), $jar));
    must('category Software', call('POST', "$api/admin/categories", null, array('name' => 'Software'), $jar));
    must('user bob', call('POST', "$api/admin/users", null, array('email' => 'bob@t.test', 'display_name' => 'Bob Smith', 'role' => 'staff', 'password' => 'Bob-Passw0rd-long-enough!'), $jar));
    must('user jane', call('POST', "$api/admin/users", null, array('email' => 'jane@t.test', 'display_name' => 'Jane Doe', 'role' => 'user', 'password' => 'Jane-Passw0rd-long-enough!'), $jar));
    $k = must('api key', call('POST', "$api/me/api-keys", null, array(
        'name' => 'hesk-import',
        'scopes' => array('tickets:write', 'users:read', 'settings:read', 'webhooks:read'),
        'expires_at' => gmdate('Y-m-d\T00:00:00\Z', time() + 90 * 86400),
    ), $jar));
    file_put_contents($work . '/key', $k['token'] . "\n");
    chmod($work . '/key', 0600);
    echo "setup done\n";
}

/* What an operator does to the map after the dry run: map "Duplicate" to Closed, the HESK category "Printers"
 * (a GHD type) by path, and a fallback category for "Legacy". */
function cmd_edit_map($file)
{
    $m = json_decode((string)file_get_contents($file), true);
    $m['statuses']['6'] = array('hesk_name' => 'Duplicate', 'tickets' => 1, 'ghd' => array('status_id' => null, 'name' => 'Closed'), 'source' => 'manual');
    $m['categories']['3']['ghd'] = array('path' => 'Hardware > Printers');
    $m['categories']['3']['source'] = 'manual';
    $m['fallback_category'] = 'Software';
    file_put_contents($file, json_encode($m, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) . "\n");
    echo "map edited\n";
}

class Ghd
{
    public $api;
    public $auth;

    public function __construct($base, $keyFile)
    {
        $this->api = $base . '/api/v1';
        $this->auth = 'ApiKey ' . trim((string)file_get_contents($keyFile));
    }

    public function get($path)
    {
        $r = call('GET', $this->api . $path, $this->auth);
        if ($r[0] !== 200) {
            fwrite(STDERR, "GET $path -> {$r[0]}\n");
            exit(2);
        }
        return $r[1];
    }

    public function tickets()
    {
        return $this->get('/tickets?scope=all&include_closed=true&limit=500');
    }

    /* trackid => ticket, read from the "HESK-Ticket:" header line of the description. */
    public function byTrackid()
    {
        $out = array();
        foreach ($this->tickets() as $t) {
            if (preg_match('/^HESK-Ticket: (\S+)$/m', (string)$t['description'], $m)) {
                $out[$m[1]][] = $t;
            }
        }
        return $out;
    }
}

function cmd_check_map($file, $phase)
{
    $m = json_decode((string)file_get_contents($file), true);
    ck('map file is valid JSON with version 1', is_array($m) && ($m['version'] ?? 0) === 1);
    $cat = $m['categories'];
    $st = $m['statuses'];
    $ow = $m['owners'];
    ck('Hardware and Software are matched by name', ($cat['2']['ghd']['path'] ?? '') === 'Hardware' && ($cat['4']['ghd']['path'] ?? '') === 'Software');
    ck('Legacy has no match', array_key_exists('ghd', $cat['7']) && $cat['7']['ghd'] === null);
    ck('HESK Resolved maps to Closed by default, New by name, Waiting reply to In Progress by default',
        ($st['3']['ghd']['name'] ?? '') === 'Closed' && ($st['3']['source'] ?? '') === 'default'
        && ($st['0']['ghd']['name'] ?? '') === 'New' && ($st['0']['source'] ?? '') === 'auto'
        && ($st['1']['ghd']['name'] ?? '') === 'In Progress' && ($st['1']['source'] ?? '') === 'default');
    ck('owner bob is matched by email, owner old has no account', !empty($ow['4']['ghd']['user_id']) && array_key_exists('ghd', $ow['9']) && $ow['9']['ghd'] === null);
    if ($phase === 'auto') {
        ck('Printers (a type in GHD) has no automatic match', $cat['3']['ghd'] === null);
        ck('custom status Duplicate has no match', $st['6']['ghd'] === null);
    } else {
        ck('manual edits survived the dry run: Duplicate -> Closed, Printers -> Hardware > Printers, fallback category',
            ($st['6']['source'] ?? '') === 'manual' && ($st['6']['ghd']['name'] ?? '') === 'Closed'
            && ($cat['3']['source'] ?? '') === 'manual' && ($cat['3']['ghd']['path'] ?? '') === 'Hardware > Printers'
            && ($m['fallback_category'] ?? '') === 'Software');
    }
}

function cmd_count($base, $key)
{
    $g = new Ghd($base, $key);
    echo count($g->tickets()) . "\n";
}

function has($hay, $needle)
{
    return strpos((string)$hay, $needle) !== false;
}

function cmd_verify_b($base, $key, $examples)
{
    $g = new Ghd($base, $key);
    $status = array();
    foreach ($g->get('/statuses') as $s) {
        $status[$s['id']] = $s['name'];
    }
    $cat = array();
    $types = array();
    foreach ($g->get('/categories') as $c) {
        $cat[$c['id']] = $c['name'];
        foreach ($g->get('/categories/' . $c['id'] . '/types') as $t) {
            $types[$t['id']] = $t['name'];
        }
    }
    $user = array();
    foreach ($g->get('/admin/users?page=1&per_page=200') as $u) {
        $user[$u['id']] = $u['email'];
    }
    $by = $g->byTrackid();
    $all = $g->tickets();
    ck('ticket count is 10', count($all) === 10, (string)count($all));
    foreach ($by as $trackid => $list) {
        ck("no duplicate for $trackid", count($list) === 1, (string)count($list));
    }

    $get = function ($trackid) use ($by, $g, $status, $cat, $user) {
        if (!isset($by[$trackid])) {
            ck("ticket $trackid exists", false);
            return null;
        }
        $t = $g->get('/tickets/' . $by[$trackid][0]['id']);
        $t['_tags'] = array_map(function ($x) {
            return $x['name'];
        }, $g->get('/tickets/' . $t['id'] . '/tags'));
        sort($t['_tags']);
        $t['_replies'] = $g->get('/tickets/' . $t['id'] . '/replies');
        $t['_status'] = $status[$t['status_id']];
        $t['_cat'] = $cat[$t['category_id']];
        $t['_assignee'] = isset($t['assignee_user_id']) ? $user[$t['assignee_user_id']] : null;
        $t['_reporter'] = isset($t['reporter_user_id']) ? $user[$t['reporter_user_id']] : null;
        $t['_description'] = (string)$by[$trackid][0]['description'];
        return $t;
    };
    $silent = function ($t, $label) {
        $bad = 0;
        foreach ($t['_replies'] as $r) {
            if ($r['notify_customer'] !== false || $r['body_format'] !== 'plain' || $r['author_name'] !== 'HESK Import') {
                $bad++;
            }
        }
        ck("$label: every reply is plain, silent and written by HESK Import", $bad === 0, "$bad bad");
    };

    // T1: account requester, owner Bob, 2 replies + note + history, custom fields, extra customers.
    if (($t = $get('Y8Z-PHV-7RW1')) !== null) {
        $d = $t['_description'];
        ck('T1 filed for the requester account jane', $t['_reporter'] === 'jane@t.test', (string)$t['_reporter']);
        ck('T1 assignee bob, priority critical, status New, category Hardware',
            $t['_assignee'] === 'bob@t.test' && $t['priority'] === 'critical' && $t['_status'] === 'New' && $t['_cat'] === 'Hardware');
        ck('T1 tag hesk-import only', $t['_tags'] === array('hesk-import'), implode(',', $t['_tags']));
        ck('T1 header starts with the marker and the track id', strpos($d, "[Imported from HESK]\nHESK-Ticket: Y8Z-PHV-7RW1\n") === 0);
        foreach (array('HESK-Opened: 2019-03-04 14:22:05 Europe/Ljubljana', 'HESK-Requester: Jane Doe <jane@t.test>',
                 'Also on the ticket: Boss Person <boss@t.test>', 'HESK-Category: Hardware (id 2)', 'HESK-Status: New (0)',
                 'HESK-Priority: Critical (0)', 'HESK-Owner: Bob Smith (bob) <bob@t.test>', 'Collaborators: Alice Ops',
                 'Linked HESK tickets: MNB-VCX-8642', 'HESK-Custom: Asset tag = ASSET-12', 'HESK-Custom: Warranty until = 2019-03-04',
                 "[End of HESK header]\n\nPrinter jams on tray 2 & tray 3.\nPlease help.") as $line) {
            ck("T1 description has: " . str_replace("\n", '\n', $line), has($d, $line));
        }
        ck('T1 description has no HTML left', !has($d, '<br') && !has($d, '&amp;'));
        $r = $t['_replies'];
        ck('T1 four replies: 2 public, a note, the history note', count($r) === 4, (string)count($r));
        if (count($r) === 4) {
            ck('T1 reply 1 is the customer reply, in order, public',
                strpos($r[0]['body'], '[HESK reply 4567 | 2019-03-05 09:10:00 Europe/Ljubljana | customer: Jane Doe <jane@t.test>]') === 0 && $r[0]['internal'] === false);
            ck('T1 reply 2 is the staff reply, public, entity decoded',
                strpos($r[1]['body'], '[HESK reply 4568 | 2019-03-05 11:00:00 Europe/Ljubljana | staff: Bob Smith (bob)]') === 0
                && has($r[1]['body'], 'Please try again & tell us.') && $r[1]['internal'] === false);
            ck('T1 reply 3 is the note, internal', strpos($r[2]['body'], '[HESK note 89 | 2019-03-05 12:00:00') === 0 && $r[2]['internal'] === true);
            ck('T1 reply 4 is the history, internal', strpos($r[3]['body'], '[HESK history | Y8Z-PHV-7RW1]') === 0 && $r[3]['internal'] === true);
        }
        $silent($t, 'T1');
    }

    // T3 (QWE): resolved in HESK, no account for the requester, owner without an account.
    if (($t = $get('QWE-RTY-5678')) !== null) {
        $d = $t['_description'];
        ck('QWE-RTY-5678 is Closed, unassigned, filed by the import account (not a guest)',
            $t['_status'] === 'Closed' && $t['_assignee'] === null && $t['_reporter'] === 'import@t.test' && !isset($t['guest_email']));
        ck('QWE-RTY-5678 tags hesk-archived and hesk-import', $t['_tags'] === array('hesk-archived', 'hesk-import'), implode(',', $t['_tags']));
        foreach (array('HESK-Requester: Old Customer <buyer@t.test>', 'HESK-Status: Resolved (3)',
                 'HESK-Owner: Old Admin (old) <old@t.test> - no matching account', 'HESK-Time-Worked: 01:30:00',
                 'HESK-Merged-From: AAA-BBB-CCC1', 'HESK-Archived: yes', 'HESK-Locked: yes',
                 'HESK-Closed: 2019-03-06 10:00:00 Europe/Ljubljana', 'HESK-Custom: Asset tag = 12345') as $line) {
            ck("QWE-RTY-5678 description has: $line", has($d, $line));
        }
    }
    // T4 (ZXC): custom status "Duplicate" mapped to Closed by hand.
    if (($t = $get('ZXC-VBN-2468')) !== null) {
        ck('ZXC-VBN-2468 (HESK Duplicate) is Closed and filed by the import account',
            $t['_status'] === 'Closed' && $t['_reporter'] === 'import@t.test' && has($t['_description'], 'HESK-Status: Duplicate (6)'));
    }
    // T2 (ABC): open guest with a second address.
    if (($t = $get('ABC-DEF-1234')) !== null) {
        ck('ABC-DEF-1234 is a guest ticket for new@x.test', ($t['guest_email'] ?? null) === 'new@x.test' && ($t['guest_name'] ?? null) === 'New Person' && $t['_reporter'] === null);
        ck('ABC-DEF-1234 lists the second address, status In Progress, category Software',
            has($t['_description'], 'Also on the ticket: cc@x.test') && $t['_status'] === 'In Progress' && $t['_cat'] === 'Software');
    }
    // T5 (LKJ): category Legacy has no match, so the fallback applies.
    if (($t = $get('LKJ-HGF-1357')) !== null) {
        ck('LKJ-HGF-1357 got the fallback category Software, status Pending (Replied), assignee bob',
            $t['_cat'] === 'Software' && $t['_status'] === 'Pending' && $t['_assignee'] === 'bob@t.test');
    }
    // T6 (POI): empty subject, bad address, 60 KB message.
    if (($t = $get('POI-UYT-9753')) !== null) {
        $d = $t['_description'];
        ck('POI-UYT-9753 subject is "(no subject)"', $t['subject'] === '(no subject)');
        ck('POI-UYT-9753 description is cut to 50,000 bytes or less and says so', strlen($d) <= 50000 && has($d, '[HESK import: message truncated,'), (string)strlen($d));
        ck('POI-UYT-9753 filed by the import account (no usable address)', $t['_reporter'] === 'import@t.test' && !isset($t['guest_email']));
        ck('POI-UYT-9753 header keeps the bad address', has($d, 'HESK-Requester: <not an email>'));
        ck('POI-UYT-9753 HTML converted: link and entity', has($d, 'Line of text with & ampersand and https://example.test/x more') && !has($d, '<a '));
    }
    // T8 (QAZ): custom priority 4 has no target.
    if (($t = $get('QAZ-WSX-1122')) !== null) {
        ck('QAZ-WSX-1122 priority falls back to medium, status In Progress', $t['priority'] === 'medium' && $t['_status'] === 'In Progress');
    }
    // T7 (MNB): type Printers by hand.
    if (($t = $get('MNB-VCX-8642')) !== null) {
        ck('MNB-VCX-8642 is in Hardware > Printers, priority low',
            $t['_cat'] === 'Hardware' && isset($t['type_id']) && ($types[$t['type_id']] ?? '') === 'Printers' && $t['priority'] === 'low');
        ck('MNB-VCX-8642 has 2 replies: a reply and a note', count($t['_replies']) === 2);
        ck('MNB-VCX-8642 has no attachment yet (this run had no --attachments)', count($g->get('/tickets/' . $t['id'] . '/attachments')) === 0);
    }
    // T10 (TGB): rated reply.
    if (($t = $get('TGB-YHN-5566')) !== null) {
        ck('TGB-YHN-5566 reply carries the rating line', count($t['_replies']) === 1 && has($t['_replies'][0]['body'], 'HESK-Rating: helpful'));
    }
    // T11 (UTF-8CH-0011): UTF-8, HTML, a cut reply.
    if (($t = $get('UTF-8CH-0011')) !== null) {
        $d = $t['_description'];
        ck('UTF-8 subject intact', $t['subject'] === "\u{010C}aj in kava: naro\u{010D}ilo \u{20AC}5 \u{2013} \u{65E5}\u{672C}\u{8A9E}", $t['subject']);
        ck('UTF-8 guest name intact', ($t['guest_name'] ?? '') === "\u{017D}an \u{0160}kofi\u{010D}" && ($t['guest_email'] ?? '') === 'zan@x.test');
        ck('HTML list becomes dashes, entities decoded', has($d, "- prvi \u{010D} \u{0161} \u{017E}\n- drugi & tretji"));
        ck('HTML link becomes text (url)', has($d, 'klikni tukaj (https://example.test/p?a=1&b=2)'));
        ck('escaped script tag stays literal text', has($d, 'Koda: <script>alert(1)</script>'));
        ck('euro sign and en dash intact', has($d, "Cena: 5 \u{20AC} \u{2013} hvala"));
        ck('no tags left', !has($d, '<b>') && !has($d, '<ul>') && !has($d, '<li>'));
        ck('custom field with UTF-8', has($d, "HESK-Custom: Asset tag = ASSET-\u{010C}\u{017D}"));
        $r = $t['_replies'];
        ck('UTF-8CH-0011 has 4 replies', count($r) === 4, (string)count($r));
        if (count($r) === 4) {
            ck('reply 4800: HTML stripped, UTF-8 intact', has($r[0]['body'], "Odgovor z HTML in \u{010D}rkami \u{0161}\u{0111}\u{010D}\u{0107}\u{017E}.\nDruga vrstica."));
            ck('reply 4801 (67 KB) is cut to 50,000 bytes or less and says so',
                strlen($r[1]['body']) <= 50000 && has($r[1]['body'], '[HESK import: message truncated,'), (string)strlen($r[1]['body']));
            ck('reply 4801 is valid UTF-8 after the cut', preg_match('//u', $r[1]['body']) === 1);
            ck('note 91 keeps its check mark', has($r[2]['body'], "preverjeno \u{2713}") && $r[2]['internal'] === true);
        }
        $silent($t, 'UTF-8CH-0011');
    }

    // No mail: email is off in the app (the importer's pre-flight reads the same field).
    $w = $g->get('/admin/security-warnings');
    ck('email is off in the app', isset($w['email']['enabled']) && $w['email']['enabled'] === false);

    if ($examples) {
        foreach (array('Y8Z-PHV-7RW1', 'QWE-RTY-5678', 'UTF-8CH-0011') as $trackid) {
            $t = $get($trackid);
            echo "\n==== EXAMPLE $trackid -> {$t['tracking_number']} | status {$t['_status']} | category {$t['_cat']} | priority {$t['priority']}"
                . ' | assignee ' . ($t['_assignee'] ?? 'none') . ' | reporter ' . ($t['_reporter'] ?? 'guest ' . ($t['guest_email'] ?? '')) . "\n";
            echo "SUBJECT: {$t['subject']}\nTAGS: " . implode(', ', $t['_tags']) . "\n--- description\n{$t['_description']}\n";
            foreach (array_slice($t['_replies'], 0, 2) as $r) {
                echo "--- " . ($r['internal'] ? 'internal note' : 'public reply') . " (notify_customer=" . var_export($r['notify_customer'], true) . ", by {$r['author_name']})\n" . mb_substr($r['body'], 0, 400) . "\n";
            }
        }
    }
}

function cmd_verify_batch($base, $key, $n)
{
    $g = new Ghd($base, $key);
    $by = $g->byTrackid();
    $subjects = array();
    $bad = 0;
    $found = 0;
    for ($i = 1; $i <= $n; $i++) {
        $trackid = sprintf('BAT-%04d-XYZ', $i);
        $list = isset($by[$trackid]) ? $by[$trackid] : array();
        if (count($list) !== 1) {
            $bad++;
            echo "FAIL: $trackid has " . count($list) . " tickets\n";
            continue;
        }
        $found++;
        $r = $g->get('/tickets/' . $list[0]['id'] . '/replies');
        if (count($r) !== 3) {
            $bad++;
            echo "FAIL: $trackid has " . count($r) . " replies, expected 3\n";
        }
    }
    ck("all $n batch tickets exist once, with 3 replies each", $bad === 0 && $found === $n, "$bad bad");
    ck('no ticket is a duplicate of another (every HESK track id once)', count(array_filter($by, function ($l) {
        return count($l) > 1;
    })) === 0);
}

function cmd_verify_att($base, $key)
{
    $g = new Ghd($base, $key);
    $by = $g->byTrackid();
    $names = function ($trackid) use ($by, $g) {
        if (!isset($by[$trackid])) {
            return null;
        }
        $n = array();
        foreach ($g->get('/tickets/' . $by[$trackid][0]['id'] . '/attachments') as $a) {
            $n[] = $a['filename'];
        }
        sort($n);
        return $n;
    };
    $n = $names('MNB-VCX-8642');
    ck('MNB-VCX-8642 has a.pdf (ticket), b.txt (reply) and c.png (note), and nothing else', $n === array('a.pdf', 'b.txt', 'c.png'), json_encode($n));
    $n = $names('POI-UYT-9753');
    ck('POI-UYT-9753 (cut message) has the full text as hesk-POI-UYT-9753-message.txt', $n === array('hesk-POI-UYT-9753-message.txt'), json_encode($n));
    if (isset($by['BOF-0003-XYZ'])) {
        $n = $names('BOF-0003-XYZ');
        ck('BOF-0003-XYZ has b.txt', $n === array('b.txt'), json_encode($n));
    }
}

function cmd_replies($base, $key, $trackid)
{
    $g = new Ghd($base, $key);
    $by = $g->byTrackid();
    echo isset($by[$trackid]) ? count($g->get('/tickets/' . $by[$trackid][0]['id'] . '/replies')) . "\n" : "-1\n";
}

$cmd = isset($argv[1]) ? $argv[1] : '';
switch ($cmd) {
    case 'setup':
        cmd_setup($argv[2], $argv[3]);
        break;
    case 'edit-map':
        cmd_edit_map($argv[2]);
        break;
    case 'check-map':
        cmd_check_map($argv[2], $argv[3]);
        break;
    case 'count':
        cmd_count($argv[2], $argv[3]);
        break;
    case 'verify-b':
        cmd_verify_b($argv[2], $argv[3], in_array('--examples', $argv, true));
        break;
    case 'verify-batch':
        cmd_verify_batch($argv[2], $argv[3], (int)$argv[4]);
        break;
    case 'verify-att':
        cmd_verify_att($argv[2], $argv[3]);
        break;
    case 'replies':
        cmd_replies($argv[2], $argv[3], $argv[4]);
        break;
    default:
        fwrite(STDERR, "unknown command\n");
        exit(2);
}
exit($FAILS === 0 ? 0 : 1);
