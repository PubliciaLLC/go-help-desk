<?php
/*
 * Checks the api() guards without a server: in a dry run, every method but GET stops with exit 70 before
 * any request is made; in offline mode every call does. Loads hesk-import.php without running main().
 * Usage: php check-guards.php
 */
$src = file_get_contents(__DIR__ . '/../hesk-import.php');
$src = str_replace('exit(main($argv));', '', $src);
$tmp = tempnam(sys_get_temp_dir(), 'hig');
file_put_contents($tmp, $src);
require $tmp;
unlink($tmp);

$bad = 0;
$expect = function ($label, $cfg, $method) use (&$bad) {
    $GLOBALS['C'] = $cfg;
    try {
        api($method, '/tickets', array('x' => 1), 'k');
        echo "FAIL: $label: no exception\n";
        $bad++;
    } catch (ImportExit $e) {
        if ($e->exitCode !== EX_BUG) {
            echo "FAIL: $label: exit code " . $e->exitCode . "\n";
            $bad++;
        } else {
            echo "ok: $label -> exit 70\n";
        }
    }
};
foreach (array('POST', 'PATCH', 'PUT', 'DELETE') as $m) {
    $expect("dry run $m", array('dry' => true, 'offline' => false, 'api_base' => 'http://127.0.0.1:1/api/v1', 'key' => null, 'timeout' => 1), $m);
}
$expect('offline GET', array('dry' => false, 'offline' => true, 'api_base' => 'http://127.0.0.1:1/api/v1', 'key' => null, 'timeout' => 1), 'GET');
exit($bad === 0 ? 0 : 1);
