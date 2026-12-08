const LACAK_SHEET = 'LACAK_SUMBER';
const LACAK_HEADERS = ['id', 'group_id', 'message_id', 'timestamp_utc', 'text_original', 'sender_name'];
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
    const deadline = Date.now() + LACAK_RUN_LIMIT_MS;
    let phase = properties.getProperty('LACAK_PHASE') || 'messages';
    if (phase !== 'messages' && phase !== 'photos') {
      throw new Error('Status sinkronisasi tidak valid.');
    }
    if (phase === 'messages') {
      const rowsById = lacakRowsById_(sheet);
      let cursor = properties.getProperty('LACAK_CURSOR') || '0';
      while (Date.now() < deadline) {
        const page = lacakFetchPage_(config, cursor);
        lacakWritePage_(config.spreadsheetId, sheet, rowsById, page.messages);
        cursor = page.next_cursor;
        properties.setProperty('LACAK_CURSOR', page.has_more ? cursor : '0');
        if (!page.has_more) {
          phase = 'photos';
          properties.setProperty('LACAK_PHASE', phase);
          break;
        }
      }
    }
    if (phase === 'photos' && Date.now() < deadline) {
      if (lacakSyncPhotos_(config, properties, deadline)) {
        properties.setProperty('LACAK_PHASE', 'messages');
        properties.setProperty('LACAK_LAST_SUCCESS', new Date().toISOString());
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
  const folderId = properties.getProperty('LACAK_DRIVE_FOLDER_ID');
  if (!baseUrl || !/^https:\/\/[a-zA-Z0-9.-]+(?::[0-9]{1,5})?$/.test(baseUrl) ||
      !apiKey || !/^[A-Za-z0-9_-]{43}$/.test(apiKey) ||
      !spreadsheetId || !/^[A-Za-z0-9_-]+$/.test(spreadsheetId) ||
      !folderId || !/^[A-Za-z0-9_-]+$/.test(folderId)) {
    throw new Error('Konfigurasi URL, API key, spreadsheet atau folder Drive tidak valid.');
  }
  const binding = baseUrl + '|' + spreadsheetId;
  const previous = properties.getProperty('LACAK_BINDING');
  if (previous && previous !== binding) {
    throw new Error('URL atau spreadsheet berubah. Ikuti prosedur bootstrap ulang di README.');
  }
  properties.setProperty('LACAK_BINDING', binding);
  const folderBinding = properties.getProperty('LACAK_FOLDER_BINDING');
  if (folderBinding && folderBinding !== folderId) {
    throw new Error('Folder Drive berubah. Ikuti prosedur bootstrap ulang di README.');
  }
  properties.setProperty('LACAK_FOLDER_BINDING', folderId);
  return {baseUrl, apiKey, spreadsheetId, folderId};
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
  let headers = sheet.getRange(1, 1, 1, LACAK_HEADERS.length).getValues()[0];
  if (headers.slice(0, 5).every((value, i) => value === LACAK_HEADERS[i]) && headers[5] === '') {
    lacakRawWrite_(spreadsheetId, 1, [['sender_name']], LACAK_SHEET, 'F', 'F');
    SpreadsheetApp.flush();
    headers = sheet.getRange(1, 1, 1, LACAK_HEADERS.length).getValues()[0];
  }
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
  values.forEach((row, i) => {
    const id = row[0];
    if (typeof id !== 'string' || !id || rows.has(id)) {
      throw new Error('ID kosong atau duplikat di tab LACAK_SUMBER. Perlu rekonsiliasi.');
    }
    rows.set(id, {row, rowNumber: i + 2});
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
    if (typeof message.sender_name !== 'string') {
      throw new Error('Nama pengirim dari backend tidak valid.');
    }
    const row = [message.id, message.group_id, message.message_id, message.timestamp, message.text, message.sender_name];
    if (rowsById.has(message.id)) {
      const {row: existing, rowNumber} = rowsById.get(message.id);
      if (existing[5] === '' && row[5] !== '' && JSON.stringify(existing.slice(0, 5)) === JSON.stringify(row.slice(0, 5))) {
        if (sheet.getRange(rowNumber, 1, 1, 1).getValues()[0][0] !== message.id) {
          throw new Error('Baris sumber berubah. Perlu rekonsiliasi.');
        }
        lacakRawWrite_(spreadsheetId, rowNumber, [[row[5]]], LACAK_SHEET, 'F', 'F');
        SpreadsheetApp.flush();
        if (sheet.getRange(rowNumber, 6, 1, 1).getValues()[0][0] !== row[5]) {
          throw new Error('Verifikasi nama pengirim gagal.');
        }
        rowsById.set(message.id, {row, rowNumber});
      } else if (JSON.stringify(existing) !== JSON.stringify(row)) {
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
  newRows.forEach((row, i) => rowsById.set(row[0], {row, rowNumber: start + i}));
}

function lacakRawWrite_(spreadsheetId, start, rows, sheetName = LACAK_SHEET, firstColumn = 'A', lastColumn = 'F') {
  const range = "'" + sheetName + "'!" + firstColumn + start + ':' + lastColumn + (start + rows.length - 1);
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
