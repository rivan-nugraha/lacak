const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

function harness() {
  const props = new Map([
    ['LACAK_BASE_URL', 'https://lacak.example'],
    ['LACAK_SYNC_API_KEY', 'a'.repeat(43)],
    ['LACAK_SPREADSHEET_ID', 'sheet-id']
  ]);
  const rows = [];
  let messages = [];
  let failAfterWrite = false;
  const sheet = {
    getLastRow: () => rows.length,
    getMaxRows: () => 1000,
    getRange: (start, column, count, width) => ({
      getValues: () => rows.slice(start - 1, start - 1 + count)
        .map(row => row.slice(column - 1, column - 1 + width))
    })
  };
  const spreadsheet = {
    getSheetByName: () => sheet,
    insertSheet: () => sheet
  };
  const response = (status, body) => ({
    getResponseCode: () => status,
    getContentText: () => JSON.stringify(body)
  });
  const context = {
    LockService: {getScriptLock: () => ({tryLock: () => true, releaseLock: () => {}})},
    PropertiesService: {getScriptProperties: () => ({
      getProperty: key => props.get(key) || null,
      setProperty: (key, value) => props.set(key, value),
      deleteProperty: key => props.delete(key)
    })},
    SpreadsheetApp: {openById: () => spreadsheet, flush: () => {}},
    ScriptApp: {getOAuthToken: () => 'oauth'},
    UrlFetchApp: {fetch: (url, options) => {
      if (url.startsWith('https://sheets.googleapis.com/')) {
        assert.match(url, /valueInputOption=RAW/);
        const data = JSON.parse(options.payload);
        const start = Number(data.range.match(/!A(\d+):/)[1]);
        data.values.forEach((row, i) => { rows[start - 1 + i] = row; });
        if (failAfterWrite && start > 1) {
          failAfterWrite = false;
          throw new Error('timeout');
        }
        return response(200, {});
      }
      assert.equal(options.headers.Authorization, 'Bearer ' + 'a'.repeat(43));
      const after = Number(new URL(url).searchParams.get('after'));
      const selected = messages.filter(message => message.cursor > after).slice(0, 50);
      return response(200, {
        messages: selected.map(({cursor, ...message}) => message),
        next_cursor: String(selected.length ? selected[selected.length - 1].cursor : after),
        has_more: messages.some(message => message.cursor > (selected.length ? selected[selected.length - 1].cursor : after))
      });
    }},
    console: {error: () => {}}
  };
  vm.createContext(context);
  vm.runInContext(fs.readFileSync(__dirname + '/Code.gs', 'utf8'), context);
  return {
    rows, props,
    run: () => context.sinkronkanLacak(),
    setMessages: value => { messages = value; },
    failAfterWrite: () => { failAfterWrite = true; }
  };
}

function message(cursor, text = 'laporan') {
  return {cursor, id: 'id-' + cursor, group_id: '123@g.us', message_id: 'wa-' + cursor, timestamp: '2026-01-01T00:00:00Z', text};
}

test('writes RAW values, paginates, and rescans without duplicates', () => {
  const h = harness();
  h.setMessages(Array.from({length: 51}, (_, i) => message(i + 1, i === 0 ? '=1+1' : 'laporan')));
  h.run();
  assert.equal(h.rows.length, 52);
  assert.equal(h.rows[1][4], '=1+1');
  assert.equal(h.props.get('LACAK_CURSOR'), '0');
  h.run();
  assert.equal(h.rows.length, 52);
  h.setMessages([message(1, '=1+1'), message(52)]);
  h.run();
  assert.equal(h.rows.length, 53);
});

test('ambiguous write is reconciled on retry without duplicating a row', () => {
  const h = harness();
  h.setMessages([message(1)]);
  h.failAfterWrite();
  assert.throws(h.run, /hasilnya belum pasti/);
  assert.equal(h.props.get('LACAK_CURSOR'), undefined);
  assert.equal(h.rows.length, 2);
  h.run();
  assert.equal(h.rows.length, 2);
  assert.ok(h.props.get('LACAK_LAST_SUCCESS'));
});

test('rescanning finds an older message when its group is selected again', () => {
  const h = harness();
  h.setMessages([message(10)]);
  h.run();
  h.setMessages([message(2), message(10)]);
  h.run();
  assert.deepEqual(h.rows.slice(1).map(row => row[0]), ['id-10', 'id-2']);
});

test('stops on duplicate IDs or changed data before advancing cursor', () => {
  const h = harness();
  h.setMessages([message(1)]);
  h.run();
  h.rows[1][4] = 'modified';
  assert.throws(h.run, /berbeda dari backend/);
  h.rows[1][4] = 'laporan';
  h.rows.push([...h.rows[1]]);
  assert.throws(h.run, /duplikat/);
  assert.equal(h.props.get('LACAK_CURSOR'), '0');
});
