"""Verify paired smoke artifacts independently of the load generator."""
import csv
import json
from collections import Counter
from pathlib import Path
import sys


def check(directory, policy, cap):
    manifest = json.loads((directory / 'manifest.json').read_text())
    with (directory / 'requests.csv').open(newline='') as f:
        rows = list(csv.DictReader(f))
    assert manifest['exit_state'] == 'complete' and not manifest['invalid_reasons']
    assert manifest['policy'] == policy and manifest['limits']['capacity'] == cap
    assert 0 < manifest['peak_running'] <= 8
    assert 0 < manifest['peak_waiting'] <= cap
    assert len(rows) == manifest['offered'] == 800
    assert Counter(r['outcome'] for r in rows) == manifest['outcomes']
    assert Counter(r['outcome'] for r in rows if r['phase'] == 'measure') == manifest['measured_outcomes']
    for i, row in enumerate(rows):
        assert int(row['id']) == i + 1
        assert int(row['scheduled_us']) == 5000 * i
        assert int(row['deadline_us']) == 5000 * i + 250000
        assert row['phase'] == ('warmup' if i < 200 else 'measure')
        if row['outcome'] == 'generator_miss':
            assert not row['sent_us'] and not row['reason']
            continue
        assert int(row['sent_us']) >= int(row['scheduled_us'])
        assert 0 <= int(row['queue_depth']) <= cap
        assert row['reason'] in ('OK', 'CANCELED', 'FULL')
        if row['reason'] == 'FULL':
            assert not row['admitted_us'] and not row['start_us']
        if row['start_us']:
            assert int(row['admitted_us']) <= int(row['start_us'])
            assert int(row['finish_us']) - int(row['start_us']) == int(row['busy_us'])
        if row['outcome'] == 'on_time':
            assert row['http_status'] == '204'
            assert int(row['received_us']) <= int(row['deadline_us'])
    return [(r['scheduled_us'], r['class'], r['deadline_us']) for r in rows]


if __name__ == '__main__':
    root = Path(sys.argv[1])
    assert check(root / 'A', 'A', 128) == check(root / 'B', 'B', 4)
    print('Paired schedules, outcomes and queue bounds verified')
