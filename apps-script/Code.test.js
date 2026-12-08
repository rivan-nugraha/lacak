const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const crypto = require('node:crypto');

function harness() {
  const props = new Map([
    ['LACAK_BASE_URL', 'https://lacak.example'],
    ['LACAK_SYNC_API_KEY', 'a'.repeat(43)],
    ['LACAK_SPREADSHEET_ID', 'sheet-id'],
    ['LACAK_DRIVE_FOLDER_ID', 'folder-id']
  ]);
  const rows = [];
  const photoRows = [];
  const files = new Map();
  let pendingUpload;
  let failUploadAfterSuccess = false;
  let messages = [];
  let photos = [];
  let failAfterWrite = false;
  const makeSheet = dataRows => ({
    getLastRow: () => dataRows.length,
    getMaxRows: () => 1000,
    getRange: (start, column, count, width) => ({
      getValues: () => dataRows.slice(start - 1, start - 1 + count)
        .map(row => Array.from({length: width}, (_, i) => row[column - 1 + i] || ''))
    })
  });
  const sheet = makeSheet(rows);
  const photoSheet = makeSheet(photoRows);
  const spreadsheet = {
    getSheetByName: name => name === 'LACAK_FOTO' ? photoSheet : sheet,
    insertSheet: name => name === 'LACAK_FOTO' ? photoSheet : sheet
  };
  const response = (status, body, headers = {}) => ({
    getResponseCode: () => status,
    getContentText: () => JSON.stringify(body),
    getHeaders: () => headers,
    getBlob: () => ({getBytes: () => [...body]})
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
    Utilities: {
      DigestAlgorithm: {SHA_256: 'sha256', MD5: 'md5'},
      computeDigest: (algo, bytes) => [...crypto.createHash(algo).update(Buffer.from(bytes)).digest()]
    },
    UrlFetchApp: {fetch: (url, options) => {
      if (url.startsWith('https://sheets.googleapis.com/')) {
        assert.match(url, /valueInputOption=RAW/);
        const data = JSON.parse(options.payload);
        const range = data.range.match(/!([A-Z])(\d+):/);
        const column = range[1].charCodeAt(0) - 65;
        const start = Number(range[2]);
        const targetRows = data.range.startsWith("'LACAK_FOTO'") ? photoRows : rows;
        data.values.forEach((row, i) => {
          targetRows[start - 1 + i] ||= [];
          row.forEach((value, j) => { targetRows[start - 1 + i][column + j] = value; });
        });
        if (failAfterWrite && targetRows === rows && start > 1) {
          failAfterWrite = false;
          throw new Error('timeout');
        }
        return response(200, {});
      }
      if (url.includes('/drive/v3/files/generateIds')) return response(200, {ids: ['drive-' + (files.size + 1)]});
      if (url.startsWith('https://www.googleapis.com/drive/v3/files/')) {
        const id = url.split('/files/')[1].split('?')[0];
        return files.has(id) ? response(200, files.get(id)) : response(404, {});
      }
      if (url === 'https://www.googleapis.com/upload/drive/v3/files?uploadType=resumable') {
        pendingUpload = JSON.parse(options.payload);
        return response(200, {}, {Location: 'https://www.googleapis.com/upload/drive/session'});
      }
      if (url === 'https://www.googleapis.com/upload/drive/session') {
        const bytes = Buffer.from(options.payload);
        files.set(pendingUpload.id, {...pendingUpload, size: String(bytes.length),
          md5Checksum: crypto.createHash('md5').update(bytes).digest('hex')});
        if (failUploadAfterSuccess) {
          failUploadAfterSuccess = false;
          throw new Error('timeout');
        }
        return response(200, {});
      }
      assert.equal(options.headers.Authorization, 'Bearer ' + 'a'.repeat(43));
      if (url.includes('/v1/sync/photos/') && url.endsWith('/content')) {
        return response(200, Buffer.from('synthetic image'));
      }
      const after = Number(new URL(url).searchParams.get('after'));
      if (url.includes('/v1/sync/photos?')) {
        const selected = photos.filter(photo => photo.cursor > after).slice(0, 50);
        return response(200, {
          photos: selected.map(({cursor, ...photo}) => photo),
          next_cursor: String(selected.length ? selected[selected.length - 1].cursor : after),
          has_more: photos.some(photo => photo.cursor > (selected.length ? selected[selected.length - 1].cursor : after))
        });
      }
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
  vm.runInContext(fs.readFileSync(__dirname + '/Photos.gs', 'utf8'), context);
  return {
    rows, photoRows, props, files,
    run: () => context.sinkronkanLacak(),
    setMessages: value => { messages = value; },
    setPhotos: value => { photos = value; },
    failAfterWrite: () => { failAfterWrite = true; },
    failUploadAfterSuccess: () => { failUploadAfterSuccess = true; }
  };
}

function message(cursor, text = 'laporan') {
  return {cursor, id: 'id-' + cursor, group_id: '123@g.us', message_id: 'wa-' + cursor, timestamp: '2026-01-01T00:00:00Z', text, sender_name: 'Pelapor'};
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

test('upgrades an existing source sheet and fills sender name safely', () => {
  const h = harness();
  h.rows.push(['id', 'group_id', 'message_id', 'timestamp_utc', 'text_original']);
  h.rows.push(['id-1', '123@g.us', 'wa-1', '2026-01-01T00:00:00Z', 'laporan']);
  h.setMessages([message(1)]);
  h.run();
  assert.equal(h.rows[0][5], 'sender_name');
  assert.equal(h.rows[1][5], 'Pelapor');
  assert.equal(h.rows.length, 2);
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

test('a Drive upload timeout is reconciled without a duplicate file', () => {
  const h = harness();
  const id = '11111111-1111-4111-8111-111111111111';
  h.setPhotos([{cursor: 1, id, source_id: null, group_id: '123@g.us', message_id: 'wa-photo',
    timestamp: '2026-01-01T00:00:00Z', mime_type: 'image/png',
    sha256: crypto.createHash('sha256').update('synthetic image').digest('hex')}]);
  h.failUploadAfterSuccess();
  assert.throws(h.run, /hasil belum pasti/);
  assert.equal(h.files.size, 1);
  assert.equal(h.props.get('LACAK_PHASE'), 'photos');
  h.run();
  assert.equal(h.files.size, 1);
  assert.equal(h.photoRows.length, 2);
  assert.equal(h.photoRows[1][5], 'UNASSIGNED');
  h.run();
  assert.equal(h.photoRows.length, 2);
});
