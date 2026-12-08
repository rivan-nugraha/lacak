const LACAK_SHEET = 'LACAK_SUMBER';
const LACAK_HEADERS = ['id', 'group_id', 'message_id', 'timestamp_utc', 'text_original'];
const LACAK_PAGE_SIZE = 50;
const LACAK_RUN_LIMIT_MS = 4 * 60 * 1000;

function sinkronkanLacak() {
  const lock = LockService.getScriptLock();
  if (!lock.tryLock(1000)) {
    throw new Error('Sinkronisasi lain masih berjalan.');
  }
  const properties = PropertiesService.getScriptProperties();
  try {
    const config = lacakConfig_(properties);
    const sheet = lacakSheet_(config.spreadsheetId);
    const rowsById = lacakRowsById_(sheet);
    let cursor = properties.getProperty('LACAK_CURSOR') || '0';
    const deadline = Date.now() + LACAK_RUN_LIMIT_MS;

    while (Date.now() < deadline) {
      const page = lacakFetchPage_(config, cursor);
      lacakWritePage_(config.spreadsheetId, sheet, rowsById, page.messages);
      cursor = page.next_cursor;
      properties.setProperty('LACAK_CURSOR', page.has_more ? cursor : '0');
      if (!page.has_more) {
        properties.setProperty('LACAK_LAST_SUCCESS', new Date().toISOString());
        properties.deleteProperty('LACAK_LAST_ERROR');
        return;
      }
    }
    properties.deleteProperty('LACAK_LAST_ERROR');
  } catch (error) {
    properties.setProperty('LACAK_LAST_ERROR', new Date().toISOString());
    console.error('Sinkronisasi LACAK gagal. Periksa konfigurasi dan izin.');
    throw error;
  } finally {
    lock.releaseLock();
  }
}

function lacakConfig_(properties) {
  const baseUrl = properties.getProperty('LACAK_BASE_URL');
  const apiKey = properties.getProperty('LACAK_SYNC_API_KEY');
  const spreadsheetId = properties.getProperty('LACAK_SPREADSHEET_ID');
  if (!baseUrl || !/^https:\/\/[a-zA-Z0-9.-]+(?::[0-9]{1,5})?$/.test(baseUrl) ||
      !apiKey || !/^[A-Za-z0-9_-]{43}$/.test(apiKey) ||
      !spreadsheetId || !/^[A-Za-z0-9_-]+$/.test(spreadsheetId)) {
    throw new Error('Properti LACAK_BASE_URL, LACAK_SYNC_API_KEY, atau LACAK_SPREADSHEET_ID tidak valid.');
  }
  const binding = baseUrl + '|' + spreadsheetId;
  const previous = properties.getProperty('LACAK_BINDING');
  if (previous && previous !== binding) {
    throw new Error('URL atau spreadsheet berubah. Ikuti prosedur bootstrap ulang di README.');
  }
  properties.setProperty('LACAK_BINDING', binding);
  return {baseUrl, apiKey, spreadsheetId};
}

function lacakSheet_(spreadsheetId) {
  const spreadsheet = SpreadsheetApp.openById(spreadsheetId);
  let sheet = spreadsheet.getSheetByName(LACAK_SHEET);
  if (!sheet) {
    sheet = spreadsheet.insertSheet(LACAK_SHEET);
  }
  if (sheet.getLastRow() === 0) {
    lacakRawWrite_(spreadsheetId, 1, [LACAK_HEADERS]);
  }
  const headers = sheet.getRange(1, 1, 1, LACAK_HEADERS.length).getValues()[0];
  if (headers.some((value, i) => value !== LACAK_HEADERS[i])) {
    throw new Error('Header tab LACAK_SUMBER tidak sesuai. Jangan mengubah kolom sumber.');
  }
  return sheet;
}

function lacakRowsById_(sheet) {
  const rows = new Map();
  const last = sheet.getLastRow();
  if (last < 2) return rows;
  const values = sheet.getRange(2, 1, last - 1, LACAK_HEADERS.length).getValues();
  values.forEach(row => {
    const id = row[0];
    if (typeof id !== 'string' || !id || rows.has(id)) {
      throw new Error('ID kosong atau duplikat di tab LACAK_SUMBER. Perlu rekonsiliasi.');
    }
    rows.set(id, row);
  });
  return rows;
}

function lacakFetchPage_(config, cursor) {
  if (!/^(0|[1-9][0-9]*)$/.test(cursor)) {
    throw new Error('Cursor tersimpan tidak valid.');
  }
  let response;
  try {
    response = UrlFetchApp.fetch(config.baseUrl + '/v1/sync/messages?limit=' + LACAK_PAGE_SIZE + '&after=' + cursor, {
      headers: {Authorization: 'Bearer ' + config.apiKey},
      muteHttpExceptions: true,
      followRedirects: false
    });
  } catch (error) {
    throw new Error('Koneksi ke backend gagal.');
  }
  if (response.getResponseCode() !== 200) {
    throw new Error('Backend sinkronisasi mengembalikan HTTP ' + response.getResponseCode() + '.');
  }
  let page;
  try {
    page = JSON.parse(response.getContentText());
  } catch (error) {
    throw new Error('Respons backend bukan JSON yang valid.');
  }
  if (!page || !Array.isArray(page.messages) || page.messages.length > LACAK_PAGE_SIZE ||
      typeof page.has_more !== 'boolean' || typeof page.next_cursor !== 'string' ||
      !/^(0|[1-9][0-9]*)$/.test(page.next_cursor) ||
      (page.messages.length === 0 && (page.has_more || page.next_cursor !== cursor)) ||
      (page.messages.length > 0 && !lacakCursorAfter_(page.next_cursor, cursor))) {
    throw new Error('Respons atau cursor backend tidak valid.');
  }
  return page;
}

function lacakCursorAfter_(next, previous) {
  return next.length > previous.length || (next.length === previous.length && next > previous);
}

function lacakWritePage_(spreadsheetId, sheet, rowsById, messages) {
  const newRows = [];
  const seen = new Set();
  messages.forEach(message => {
    if (!message || ['id', 'group_id', 'message_id', 'timestamp', 'text']
      .some(key => typeof message[key] !== 'string' || !message[key]) || seen.has(message.id)) {
      throw new Error('Pesan backend tidak valid atau memiliki ID duplikat.');
    }
    seen.add(message.id);
    const row = [message.id, message.group_id, message.message_id, message.timestamp, message.text];
    if (rowsById.has(message.id)) {
      if (JSON.stringify(rowsById.get(message.id)) !== JSON.stringify(row)) {
        throw new Error('Data sumber di spreadsheet berbeda dari backend. Perlu rekonsiliasi.');
      }
    } else {
      newRows.push(row);
    }
  });
  if (newRows.length === 0) return;

  const start = sheet.getLastRow() + 1;
  const required = start + newRows.length - 1;
  if (required > sheet.getMaxRows()) {
    sheet.insertRowsAfter(sheet.getMaxRows(), required - sheet.getMaxRows());
  }
  lacakRawWrite_(spreadsheetId, start, newRows);
  SpreadsheetApp.flush();
  const written = sheet.getRange(start, 1, newRows.length, LACAK_HEADERS.length).getValues();
  if (JSON.stringify(written) !== JSON.stringify(newRows)) {
    throw new Error('Verifikasi penulisan spreadsheet gagal. Cursor tidak diperbarui.');
  }
  newRows.forEach(row => rowsById.set(row[0], row));
}

function lacakRawWrite_(spreadsheetId, start, rows) {
  const range = "'" + LACAK_SHEET + "'!A" + start + ':E' + (start + rows.length - 1);
  const url = 'https://sheets.googleapis.com/v4/spreadsheets/' + encodeURIComponent(spreadsheetId) +
    '/values/' + encodeURIComponent(range) + '?valueInputOption=RAW';
  let response;
  try {
    response = UrlFetchApp.fetch(url, {
      method: 'put',
      contentType: 'application/json',
      headers: {Authorization: 'Bearer ' + ScriptApp.getOAuthToken()},
      payload: JSON.stringify({range, majorDimension: 'ROWS', values: rows}),
      muteHttpExceptions: true,
      followRedirects: false
    });
  } catch (error) {
    throw new Error('Penulisan spreadsheet gagal atau hasilnya belum pasti. Jalankan ulang untuk rekonsiliasi.');
  }
  if (response.getResponseCode() !== 200) {
    throw new Error('Penulisan spreadsheet mengembalikan HTTP ' + response.getResponseCode() + '.');
  }
}
