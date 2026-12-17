<?php
/*
 * Assertions over the offline dry-run outputs written by run-offline.sh.
 * Usage: php check-offline.php FIRST_REPORT MAIN_REPORT MAP_FILE ATTACHMENT_REPORT GUEST_REPORT
 *   FIRST_REPORT       dry run before the manual edit of status 6
 *   MAIN_REPORT        dry run -v after the manual edit (groups, order, request bodies)
 *   ATTACHMENT_REPORT  dry run with --attachments
 *   GUEST_REPORT       dry run with --closed-requester guest
 * Exit 0 when every check passes, 1 otherwise.
 */
list(, $firstFile, $mainFile, $mapFile, $attFile, $guestFile) = $argv;
$fail = array();
$check = function ($ok, $what) use (&$fail) {
    if (!$ok) {
        $fail[] = $what;
    }
};
$load = function ($file) {
    $j = json_decode((string)file_get_contents($file), true);
    return is_array($j) ? $j : null;
};
$byTrack = function ($report) {
    $out = array();
    foreach ($report['tickets'] as $t) {
        $out[$t['trackid']] = $t;
    }
    return $out;
};
$order = function ($report) {
    $out = array();
    foreach ($report['tickets'] as $t) {
        $out[] = $t['trackid'];
    }
    return $out;
};

$first = $load($firstFile);
$main = $load($mainFile);
$map = $load($mapFile);
$att = $load($attFile);
$guest = $load($guestFile);
if (!$first || !$main || !$map || !$att || !$guest) {
    fwrite(STDERR, "FAIL: unreadable output\n");
    exit(1);
}
$hours = function ($n) {
    return round($n / 40, 1);
};

/* 1. Before the manual edit: status 6 has no target, so T4 is an open ticket on the guest path. */
$check(count($first['tickets']) === 9, 'first run: nine tickets selected (T9 excluded by --since)');
$f = $byTrack($first);
$check(isset($f['ZXC-VBN-2468']) && $f['ZXC-VBN-2468']['group'] === 'open_guest', 'first run: T4 (status 6, no target) is open_guest');
$check($first['guest_path']['open_guest'] === 6, 'first run: six open guest-path tickets, got ' . $first['guest_path']['open_guest']);
$check($first['guest_path']['closed_under_importer'] === 1, 'first run: one closed-under-importer ticket (T3)');

/* 2. The map: manual edit kept, groups by target status. */
$check(isset($map['statuses']['6']) && $map['statuses']['6']['source'] === 'manual', 'manual status 6 entry is kept by the dry run');
$check(isset($map['statuses']['6']['ghd']['name']) && $map['statuses']['6']['ghd']['name'] === 'Closed', 'manual status 6 targets Closed');
$check(isset($map['categories']['7']) && $map['categories']['7']['ghd'] === null, 'category Legacy (7) has no target');
$check(isset($map['categories']['2']['ghd']['category_id']), 'flat category Hardware (2) matched by name');
$check(isset($map['priorities']['4']) && $map['priorities']['4']['hesk_name'] === 'Urgent', 'custom priority 4 is named Urgent');
$check(!isset($map['custom_fields']['custom3']), 'custom3 (use 0) is not in the map');
$check(isset($map['custom_fields']['custom1']), 'custom1 is in the map');
$check(isset($map['owners']['4']['ghd']['user_id']), 'owner bob (4) matched to a staff account');
$check(isset($map['owners']['9']) && $map['owners']['9']['ghd'] === null, 'owner old (9) has no account');

/* 3. Main run: counts, groups, order. */
$m = $byTrack($main);
$check(count($main['tickets']) === 9, 'main run: nine tickets');
$check($main['guest_path']['account'] === 1, 'main run: one account ticket');
$check($main['guest_path']['closed_under_importer'] === 2, 'main run: two closed-under-importer tickets (T3, T4)');
$check($main['guest_path']['open_guest'] === 5, 'main run: five open guest-path tickets, got ' . $main['guest_path']['open_guest']);
$check(abs($main['guest_path']['hours_at_40_per_hour'] - $hours(5)) < 0.001, 'main run: hours estimate counts the open group only');
$expected = array('Y8Z-PHV-7RW1', 'QWE-RTY-5678', 'ZXC-VBN-2468', 'POI-UYT-9753', 'TGB-YHN-5566',
    'QAZ-WSX-1122', 'MNB-VCX-8642', 'LKJ-HGF-1357', 'ABC-DEF-1234');
$check($order($main) === $expected, 'processing order: accounts, then closed/no-address oldest first, then guest path newest lastchange first; got ' . implode(' ', $order($main)));
$check($m['Y8Z-PHV-7RW1']['group'] === 'account', 'T1 group is account');
$check($m['QWE-RTY-5678']['group'] === 'closed_importer', 'T3 (resolved, no account) group is closed_importer');
$check($m['ZXC-VBN-2468']['group'] === 'closed_importer', 'T4 (Duplicate, target Closed, no account) group is closed_importer');
$check($m['POI-UYT-9753']['group'] === 'none', 'T6 (no usable address) group is none');
$check($m['ABC-DEF-1234']['group'] === 'open_guest', 'T2 (open, no account) group is open_guest');

/* 4. Request bodies (main run is -v). */
$req = function ($track) use ($m) {
    return isset($m[$track]['create_request']) ? $m[$track]['create_request'] : null;
};
$t1 = $req('Y8Z-PHV-7RW1');
$check($t1 !== null && $t1['shape'] === 1 && isset($t1['body']['reporter_user_id']) && !isset($t1['body']['reporter_email']), 'T1 body: reporter_user_id only');
$t2 = $req('ABC-DEF-1234');
$check($t2 !== null && $t2['shape'] === 2 && $t2['body']['reporter_email'] === 'new@x.test' && !isset($t2['body']['reporter_user_id']), 'T2 body: guest path with reporter_email');
foreach (array('QWE-RTY-5678' => 'HESK-Requester: Old Customer <buyer@t.test>',
    'ZXC-VBN-2468' => 'HESK-Requester: Esc Alator <esc@t.test>') as $track => $line) {
    $r = $req($track);
    $check($r !== null, $track . ': create request is present');
    if ($r === null) {
        continue;
    }
    $check(!isset($r['body']['reporter_email']) && !isset($r['body']['reporter_user_id']), $track . ': closed no-account body has neither reporter_email nor reporter_user_id');
    $check(strpos($r['body']['description'], $line) !== false, $track . ': header carries ' . $line);
}
$t4 = $req('ZXC-VBN-2468');
$check($t4 !== null && strpos($t4['body']['description'], 'HESK-Status: Duplicate (6)') !== false, 'T4 header keeps the original HESK status name Duplicate');

/* 5. Attachments (unchanged behaviour). */
$t7 = $byTrack($att)['MNB-VCX-8642'];
$byName = array();
foreach ($t7['attachments'] as $a) {
    $byName[$a['name']] = $a;
}
$check(isset($byName['a.pdf']) && $byName['a.pdf']['result'] === 'would_upload', 'a.pdf would be uploaded');
$check(isset($byName['b.txt']) && $byName['b.txt']['result'] === 'would_upload', 'reply file b.txt would be uploaded');
$check(isset($byName['c.png']) && $byName['c.png']['result'] === 'would_upload', 'note file c.png would be uploaded');
$check(isset($byName['missing.doc']) && $byName['missing.doc']['reason'] === 'missing_file', 'missing.doc is missing_file');
$check(isset($byName['orphan.txt']) && $byName['orphan.txt']['reason'] === 'orphan', 'orphan.txt is reported as orphan, not uploaded');

/* 6. Closed tickets on the guest path (--closed-requester guest). */
$check($guest['guest_path']['closed_guest'] === 2, 'guest policy: two closed tickets on the guest path');
$check($guest['guest_path']['closed_under_importer'] === 0, 'guest policy: no closed-under-importer tickets');
$check(abs($guest['guest_path']['hours_at_40_per_hour'] - $hours(5)) < 0.001, 'guest policy: hours still the open group only');
$g = $byTrack($guest);
$check($g['QWE-RTY-5678']['group'] === 'closed_guest', 'guest policy: T3 is closed_guest');
$guestOrder = $order($guest);
$check(end($guestOrder) === 'QWE-RTY-5678', 'guest policy: oldest lastchange (T3) is processed last');

$ok = count($fail) === 0;
if (!$ok) {
    foreach ($fail as $f2) {
        fwrite(STDERR, 'FAIL: ' . $f2 . "\n");
    }
    exit(1);
}
echo "checks passed: groups, order, request bodies, attachments, guest policy\n";
exit(0);
