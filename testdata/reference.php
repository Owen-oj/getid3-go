<?php
// Records what the original getID3 reports for each sample, as reference/*.json.
// Usage: php reference.php /path/to/getID3   (commit 8cfebecc)
require $argv[1] . '/getid3/getid3.php';
@mkdir(__DIR__ . '/reference');
foreach (glob(__DIR__ . '/*.*') as $file) {
	if (preg_match('#\.(sh|php|png)$#', $file)) continue;
	$g = new getID3;
	$g->option_md5_data = false;
	$i = $g->analyze($file);
	$g->CopyTagsToComments($i);
	$pick = function ($a, $keys) { return array_intersect_key($a ?? [], array_flip($keys)); };
	$pics = array_map(function ($p) { return ['mime' => $p['image_mime'] ?? '', 'size' => strlen($p['data'] ?? '')]; }, $i['comments']['picture'] ?? []);
	$tags = $i['comments'] ?? [];
	unset($tags['picture']);
	$out = $pick($i, ['fileformat', 'mime_type', 'playtime_seconds', 'bitrate', 'avdataoffset', 'avdataend', 'error', 'warning'])
		+ ['audio' => $pick($i['audio'] ?? [], ['dataformat', 'codec', 'encoder', 'sample_rate', 'channels', 'bits_per_sample', 'bitrate', 'bitrate_mode', 'lossless'])]
		+ ['video' => $pick($i['video'] ?? [], ['dataformat', 'codec', 'fourcc', 'resolution_x', 'resolution_y', 'frame_rate', 'bitrate', 'rotate'])]
		+ ['tags' => $tags, 'tag_sources' => array_keys($i['tags'] ?? []), 'pictures' => $pics];
	file_put_contents(__DIR__ . '/reference/' . basename($file) . '.json',
		json_encode($out, JSON_PRETTY_PRINT | JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_INVALID_UTF8_SUBSTITUTE) . "\n");
}
