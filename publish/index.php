<?php
if (isset($_GET['zip'])) {
	$name = (string)$_GET['zip'];
	$dated = preg_match('/^[A-Za-z0-9][A-Za-z0-9._-]*$/', $name)
		? (glob(__DIR__.'/'.$name.'-[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9].zip') ?: [])
		: [];
	if (count($dated) !== 1) {
		http_response_code(404);
		exit;
	}
	header('Cache-Control: no-store');
	header('Location: '.basename($dated[0]), true, 302);
	exit;
}

$zips = glob(__DIR__.'/*-[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9].zip') ?: [];

$notes = [];
$notesFile = __DIR__.'/vehicles.json';
if (is_file($notesFile)) {
	$decoded = json_decode((string)file_get_contents($notesFile), true);
	if (is_array($decoded)) {
		$notes = $decoded;
	}
}

// concernPair is [x, y] from an x/y grade, or null when the grade is "-".
function concernPair(string $grade): ?array {
	if (!preg_match('/^(\d+)\/(\d+)$/', $grade, $m)) {
		return null;
	}
	return [(int)$m[1], (int)$m[2]];
}

// hasConcerns is a scored non-shape count above 0. "-", blank, and 0/y stay unmarked.
function hasConcerns(string $grade): bool {
	$p = concernPair($grade);
	return $p !== null && $p[0] > 0;
}

const concernKinds = 'an unreadable body, a zero body when a peer is not zero, a shape that disagrees with storage, a missing axis, no scale, a peer shape that cannot be compared, or a remaining lint finding';

// concernTitle is the hover text for one Concerns cell.
function concernTitle(string $grade, string $tip): string {
	if ($tip !== '') {
		return $tip;
	}
	$p = concernPair($grade);
	if ($p === null) {
		return 'Not scored';
	}
	if ($p[1] === 0) {
		return 'No tuner map concerns';
	}
	$maps = $p[1] === 1 ? '1 tuner map needs' : $p[1].' tuner maps need';
	return $maps.' a check: '.concernKinds;
}

// concernTipHtml is the hover box: one issue per line, shape and same span quiet.
function concernTipHtml(string $tip): string {
	$lines = explode("\n", $tip);
	foreach ($lines as $i => $line) {
		$esc = htmlspecialchars($line);
		$lines[$i] = str_starts_with($line, 'shape:') || str_starts_with($line, 'same span:')
			? '<span class="quiet">'.$esc.'</span>'
			: $esc;
	}
	return implode("\n", $lines);
}

function note(string $name, array $notes): array {
	if (isset($notes[$name])) {
		return $notes[$name];
	}
	$part = preg_replace('/-[^-]+$/', '', $name);
	$part = preg_replace('/[A-Z]+$/', '', $part);
	return array_pad($notes[$part] ?? [], 11, '');
}

function maps(string $path, string $name): ?int {
	$zip = new ZipArchive();
	if ($zip->open($path) !== true) {
		return null;
	}
	$json = $zip->getFromName($name.'.json');
	$zip->close();
	if ($json === false) {
		return null;
	}
	return substr_count($json, '"shape":');
}

function codeCell(string $code, string $name): string {
	$esc = htmlspecialchars($code);
	if ($code === '') {
		return $esc;
	}
	return '<a href="https://projects.nyet.org/ecu-shape/?pn='.htmlspecialchars(rawurlencode($name)).'">'.$esc.'</a>';
}

function yearStart(string $year): float {
	if (preg_match('/^\d+(?:\.\d+)?/', $year, $m)) {
		return (float)$m[0];
	}
	return INF;
}

$rows = [];
foreach ($zips as $path) {
	$file = basename($path);
	$stem = substr($file, 0, -4);
	$date = substr($stem, strrpos($stem, '-') + 1);
	$name = substr($stem, 0, -strlen($date) - 1);
	$rows[] = [$file, $name, $date, note($name, $notes), maps($path, $name)];
}
usort($rows, function (array $a, array $b): int {
	$va = $a[3][3];
	$vb = $b[3][3];
	if (($va === '') !== ($vb === '')) {
		return ($va === '') <=> ($vb === '');
	}
	$c = strcasecmp($va, $vb);
	if ($c !== 0) {
		return $c;
	}
	$ya = yearStart($a[3][4]);
	$yb = yearStart($b[3][4]);
	if ($ya !== $yb) {
		return $ya <=> $yb;
	}
	$c = strcmp($a[3][4], $b[3][4]);
	if ($c !== 0) {
		return $c;
	}
	$c = strcmp($a[3][2], $b[3][2]);
	return $c !== 0 ? $c : strcmp($a[1], $b[1]);
});
?>
<!DOCTYPE html>
<meta charset="utf-8">
<title>Map definitions</title>
<style>
body { font: 16px/1.45 system-ui, sans-serif; max-width: 76rem; margin: 2rem auto; padding: 0 1rem; }
li { margin: 0.35rem 0; }
code { font-size: 0.95em; }
table { border-collapse: collapse; width: 100%; }
th, td { text-align: left; padding: 0.3rem 0.7rem 0.3rem 0; vertical-align: baseline; white-space: nowrap; }
thead th { font-weight: 600; border-bottom: 1px solid #ccc; }
thead button { font: inherit; font-weight: 600; background: none; border: 0; padding: 0; color: inherit; cursor: pointer; }
thead .num button { display: block; width: 100%; text-align: right; }
tr.group th { border-top: 1px solid #ccc; border-bottom: 0; padding-top: 0.9rem; font-weight: 600; }
tr.group:first-child th { border-top: 0; padding-top: 0.6rem; }
.num { text-align: right; font-variant-numeric: tabular-nums; }
.low { font-weight: 600; }
td.tip { position: relative; cursor: help; }
td.tip .tipbox { display: none; position: absolute; right: 0; z-index: 2; margin-top: 0.2rem; padding: 0.4rem 0.6rem; background: #fff; border: 1px solid #ccc; text-align: left; font-weight: 400; white-space: pre-wrap; width: max-content; max-width: min(28rem, 90vw); max-height: 16rem; overflow: auto; }
td.tip .tipbox .quiet { font-size: 0.85em; font-style: italic; color: #666; }
td.tip:hover .tipbox, td.tip:focus .tipbox { display: block; }
</style>
<p><a href="../">Parent directory</a></p>
<h1>Map definitions for Bosch ME7 and related ECUs</h1>
<p><strong>Autodetected map definitions may have errors.</strong></p>
<?php
$cols = [
	['image', 'Image', false],
	['ecu', 'ECU', false],
	['engine', 'Engine', false],
	['code', 'Code', false],
	['year', 'Year', false],
	['gearbox', 'Gearbox', false],
	['market', 'Market', false],
	['stage', 'Stage', false],
	['source', 'Source', false],
	['concerns', 'Concerns', true],
	['maps', 'Maps', true],
	['date', 'Last modified', true],
];
?>
<table>
<thead>
<tr>
<?php foreach ($cols as [$key, $label, $num]): ?>
<th<?= $num ? ' class="num"' : '' ?> aria-sort="none"><button type="button" data-key="<?= $key ?>"<?= $key === 'concerns' ? ' title="'.htmlspecialchars('x/y: tuner maps with a problem other than shape, then every tuner map with '.concernKinds).'"' : '' ?>><?= htmlspecialchars($label) ?></button></th>
<?php endforeach ?>
</tr>
</thead>
<tbody id="defs">
<?php $group = null; ?>
<?php foreach ($rows as [$file, $name, $date, $cells, $count]): ?>
<?php $cells = array_pad($cells, 11, ''); ?>
<?php if ($cells[3] !== $group): $group = $cells[3]; ?>
<tr class="group"><th colspan="<?= count($cols) ?>"><?= htmlspecialchars($group) ?></th></tr>
<?php endif ?>
<tr data-image="<?= htmlspecialchars($name) ?>" data-ecu="<?= htmlspecialchars($cells[0]) ?>" data-engine="<?= htmlspecialchars($cells[1]) ?>" data-code="<?= htmlspecialchars($cells[2]) ?>" data-vehicle="<?= htmlspecialchars($cells[3]) ?>" data-year="<?= htmlspecialchars($cells[4]) ?>" data-gearbox="<?= htmlspecialchars($cells[5]) ?>" data-market="<?= htmlspecialchars($cells[6]) ?>" data-stage="<?= htmlspecialchars($cells[7]) ?>" data-concerns="<?= htmlspecialchars($cells[8]) ?>" data-source="<?= htmlspecialchars($cells[9]) ?>" data-maps="<?= $count === null ? '' : (string)$count ?>" data-date="<?= htmlspecialchars($date) ?>">
<td><a href="<?= htmlspecialchars($name) ?>.zip"><code><?= htmlspecialchars($name) ?></code></a></td>
<?php foreach ([0, 1, 2, 4, 5, 6, 7] as $i): ?>
<td><?= $i === 2 ? codeCell($cells[2], $name) : htmlspecialchars($cells[$i]) ?></td>
<?php endforeach ?>
<td><?= htmlspecialchars($cells[9]) ?></td>
<?php $tip = concernTitle($cells[8], $cells[10]); ?>
<td class="num tip<?= hasConcerns($cells[8]) ? ' low' : '' ?>" tabindex="0" aria-label="<?= htmlspecialchars(str_replace("\n", '; ', $tip)) ?>"><span class="tipbox"><?= concernTipHtml($tip) ?></span><?= htmlspecialchars($cells[8]) ?></td>
<td class="num"><?= $count === null ? '' : number_format($count) ?></td>
<td class="num"><a href="<?= htmlspecialchars($file) ?>"><?= htmlspecialchars($date) ?></a></td>
</tr>
<?php endforeach ?>
</tbody>
</table>
<script>
(function () {
	const tbody = document.getElementById('defs');
	const heads = document.querySelectorAll('thead button');
	const startDesc = {concerns: true, maps: true, date: true};
	let key = '';
	let desc = false;

	function val(row, k) {
		return row.dataset[k] || '';
	}

	function cmpText(a, b) {
		return a.localeCompare(b, undefined, {sensitivity: 'base', numeric: true});
	}

	function cmpPrimary(a, b, k) {
		if (k === 'year') {
			const year = function (s) {
				const m = /^(\d+(?:\.\d+)?)/.exec(s);
				return m ? [parseFloat(m[1]), s] : [Infinity, s];
			};
			const pa = year(val(a, 'year'));
			const pb = year(val(b, 'year'));
			if (pa[0] !== pb[0]) {
				return pa[0] < pb[0] ? -1 : 1;
			}
			return cmpText(pa[1], pb[1]);
		}
		if (k === 'vehicle') {
			const va = val(a, 'vehicle');
			const vb = val(b, 'vehicle');
			if ((va === '') !== (vb === '')) {
				return va === '' ? 1 : -1;
			}
			return cmpText(va, vb);
		}
		if (k === 'stage' || k === 'source') {
			const order = {
				stage: {'1': 1, '2': 2, '3-': 3, '3': 4, '3+': 5, 'S+': 6},
				source: {verified: 1, DAMOS: 2, matched: 3, handmade: 4, detected: 5},
			}[k];
			return (order[val(a, k)] || 0) - (order[val(b, k)] || 0);
		}
		if (k === 'concerns') {
			const pair = function (s) {
				const m = /^(\d+)\/(\d+)$/.exec(s);
				return m ? [Number(m[1]), Number(m[2])] : [-1, -1];
			};
			const pa = pair(val(a, 'concerns'));
			const pb = pair(val(b, 'concerns'));
			if (pa[0] !== pb[0]) {
				return pa[0] < pb[0] ? -1 : 1;
			}
			if (pa[1] !== pb[1]) {
				return pa[1] < pb[1] ? -1 : 1;
			}
			return 0;
		}
		if (k === 'maps' || k === 'date') {
			const num = function (row) {
				const s = val(row, k);
				return s === '' ? -Infinity : Number(s);
			};
			const na = num(a);
			const nb = num(b);
			if (na !== nb) {
				return na < nb ? -1 : 1;
			}
			return 0;
		}
		return cmpText(val(a, k), val(b, k));
	}

	function tie(a, b) {
		for (const k of ['vehicle', 'year', 'code', 'image']) {
			const c = cmpPrimary(a, b, k);
			if (c) {
				return c;
			}
		}
		return 0;
	}

	function rebuild() {
		const rows = [...tbody.querySelectorAll('tr[data-image]')];
		rows.sort(function (a, b) {
			const g = cmpPrimary(a, b, 'vehicle');
			if (g) {
				return g;
			}
			if (key === '') {
				return tie(a, b);
			}
			if (key === 'stage' || key === 'concerns' || key === 'source') {
				const ea = val(a, key) === '';
				const eb = val(b, key) === '';
				if (ea !== eb) {
					return ea ? 1 : -1;
				}
			}
			const c = cmpPrimary(a, b, key);
			if (c) {
				return desc ? -c : c;
			}
			return tie(a, b);
		});
		tbody.replaceChildren();
		let prev = null;
		for (const row of rows) {
			const v = val(row, 'vehicle');
			if (v !== prev) {
				const tr = document.createElement('tr');
				tr.className = 'group';
				const th = document.createElement('th');
				th.colSpan = heads.length;
				th.textContent = v;
				tr.append(th);
				tbody.append(tr);
				prev = v;
			}
			tbody.append(row);
		}
		for (const btn of heads) {
			const on = btn.dataset.key === key;
			btn.closest('th').setAttribute('aria-sort', on ? (desc ? 'descending' : 'ascending') : 'none');
		}
	}

	for (const btn of heads) {
		btn.addEventListener('click', function () {
			const k = btn.dataset.key;
			if (k === key) {
				desc = !desc;
			} else {
				key = k;
				desc = !!startDesc[k];
			}
			rebuild();
		});
	}
})();
</script>
<h2>Stage</h2>
<ul>
<li>1, 2, 3-, 3, then 3+. An open stage 1 is <code>-</code>. <code>-</code> when the image is not in the locate set (for example M3.8 / M5.9), and for <code>DAMOS</code>.</li>
</ul>
<h2>Source</h2>
<ul>
<li><code>verified</code> - A person checked every definition against the image.</li>
<li><code>DAMOS</code> - From the Bosch DAMOS or A2L. Canonical.</li>
<li><code>matched</code> - Found by program, and every name in the reference it replaced is at the same address, apart from known exceptions such as <code>ESKONF</code>.</li>
<li><code>handmade</code> - Made by hand, and no one has verified it.</li>
<li><code>detected</code> - Found by program, with no reference or one that only partly agrees.</li>
</ul>
<h2>Concerns</h2>
<ul>
<li><code>x/y</code>: <code>x</code> is maps in the zip with a problem other than shape or a same-span alias, <code>y</code> is every tuner map with <?= htmlspecialchars(concernKinds) ?>, plus every map a remaining lint finding names. Shown for <code>detected</code>, <code>matched</code>, <code>handmade</code>, and <code>verified</code> in the locate set.</li>
<li><code>-</code> outside that set, and for <code>DAMOS</code>, unless a lint finding remains.</li>
<li><code>x</code> above 0 is marked. Hover the count for the maps, grouped by issue, with shape last, then the lint lines grouped by rule. A remaining same-span pair is listed as <code>same span</code> and does not raise <code>x</code>. Open those maps in the zip and check them against the image before writing. The map comment names an unreadable body, a zero body when a peer is not zero, a missing axis, or a missing scale.</li>
</ul>
<h2>Inside a zip</h2>
<ul>
<li><code>.json</code> - Full canonical definition. All other formats are generated from it.</li>
<li><code>.kp</code> - WinOLS map pack.</li>
<li><code>.xdf</code> - Full TunerPro definition. TunerPro may not load a large full XDF, consider using the "tuner" subset.</li>
<li><code>.meta.json</code> - Data the XDF cannot hold. Kept next its XDF.</li>
<li><code>.csv</code> - WinOLS map list plus the scanned cell extremes (Value min, Value max, Value min*1, Value max*1).</li>
<li><code>-tuner.xdf</code>, <code>-tuner.meta.json</code>, <code>-tuner.csv</code> - ME7 only: the tuning maps, filed by category. Open this XDF in TunerPro.</li>
</ul>
<p>Generated by <a href="https://github.com/nyetlabs/me7-logger">me7-logger</a> and <a href="https://github.com/nyetlabs/xdfkit">xdfkit</a>. It may change or disappear without notice. No warranty: check every map against your image before writing anything to an ECU.</p>
