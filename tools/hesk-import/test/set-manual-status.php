<?php
/*
 * Test helper: edits a map file the way a person would. Sets HESK status 6 ("Duplicate")
 * to the GHD status Closed, with source "manual". Usage: php set-manual-status.php MAP_FILE
 */
$file = $argv[1];
$map = json_decode((string)file_get_contents($file), true);
if (!is_array($map)) {
    fwrite(STDERR, "cannot read $file\n");
    exit(1);
}
$map['statuses']['6'] = array(
    'hesk_name' => 'Duplicate', 'tickets' => 1,
    'ghd' => array('status_id' => null, 'name' => 'Closed'),
    'source' => 'manual',
);
file_put_contents($file, json_encode($map, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE) . "\n");
echo "manual status 6 -> Closed set in $file\n";
