const LACAK_PHOTO_SHEET = 'LACAK_FOTO';
const LACAK_PHOTO_HEADERS = ['id', 'source_id', 'group_id', 'message_id', 'timestamp_utc', 'status', 'drive_url', 'sha256'];

function lacakSyncPhotos_(config, properties, deadline) {
  const spreadsheet = SpreadsheetApp.openById(config.spreadsheetId);
  let sheet = spreadsheet.getSheetByName(LACAK_PHOTO_SHEET);
  if (!sheet) sheet = spreadsheet.insertSheet(LACAK_PHOTO_SHEET);
  if (sheet.getLastRow() === 0) {
    lacakRawWrite_(config.spreadsheetId, 1, [LACAK_PHOTO_HEADERS], LACAK_PHOTO_SHEET, 'A', 'H');
    SpreadsheetApp.flush();
  }
  const header = sheet.getRange(1, 1, 1, LACAK_PHOTO_HEADERS.length).getValues()[0];
  if (JSON.stringify(header) !== JSON.stringify(LACAK_PHOTO_HEADERS)) {
    throw new Error('Header tab LACAK_FOTO tidak sesuai.');
  }
  const rows = new Map();
  if (sheet.getLastRow() > 1) {
    sheet.getRange(2, 1, sheet.getLastRow() - 1, 8).getValues().forEach(row => {
      if (typeof row[0] !== 'string' || !row[0] || rows.has(row[0])) {
        throw new Error('ID foto kosong atau duplikat. Perlu rekonsiliasi.');
      }
      rows.set(row[0], row);
    });
  }
  let cursor = properties.getProperty('LACAK_PHOTO_CURSOR') || '0';
  while (Date.now() < deadline) {
    const page = lacakFetchPhotos_(config, cursor);
    const seen = new Set();
    for (const photo of page.photos) {
      if (Date.now() >= deadline) return false;
      if (seen.has(photo.id)) throw new Error('ID foto duplikat dalam respons backend.');
      seen.add(photo.id);
      const status = photo.source_id === null ? 'UNASSIGNED' : 'MATCHED';
      const expected = [photo.id, photo.source_id || '', photo.group_id, photo.message_id, photo.timestamp, status];
      if (rows.has(photo.id)) {
        const row = rows.get(photo.id);
        if (JSON.stringify(row.slice(0, 6)) !== JSON.stringify(expected) || row[7] !== photo.sha256 || !row[6]) {
          throw new Error('Data foto di spreadsheet berbeda dari backend. Perlu rekonsiliasi.');
        }
        properties.deleteProperty('LACAK_FILE_' + photo.id);
        continue;
      }
      const fileId = lacakDrivePhoto_(config, properties, photo);
      const row = [...expected, 'https://drive.google.com/file/d/' + fileId + '/view', photo.sha256];
      const start = sheet.getLastRow() + 1;
      if (start > sheet.getMaxRows()) sheet.insertRowsAfter(sheet.getMaxRows(), 1);
      lacakRawWrite_(config.spreadsheetId, start, [row], LACAK_PHOTO_SHEET, 'A', 'H');
      SpreadsheetApp.flush();
      if (JSON.stringify(sheet.getRange(start, 1, 1, 8).getValues()[0]) !== JSON.stringify(row)) {
        throw new Error('Verifikasi baris foto gagal.');
      }
      rows.set(photo.id, row);
      properties.deleteProperty('LACAK_FILE_' + photo.id);
    }
    cursor = page.next_cursor;
    properties.setProperty('LACAK_PHOTO_CURSOR', page.has_more ? cursor : '0');
    if (!page.has_more) return true;
  }
  return false;
}

function lacakFetchPhotos_(config, cursor) {
  if (!/^(0|[1-9][0-9]*)$/.test(cursor)) throw new Error('Cursor foto tidak valid.');
  const response = lacakRequest_(config.baseUrl + '/v1/sync/photos?limit=50&after=' + cursor, {
    headers: {Authorization: 'Bearer ' + config.apiKey}, muteHttpExceptions: true, followRedirects: false
  });
  if (response.getResponseCode() !== 200) throw new Error('Backend foto mengembalikan HTTP ' + response.getResponseCode() + '.');
  let page;
  try { page = JSON.parse(response.getContentText()); } catch (error) { throw new Error('Respons foto bukan JSON valid.'); }
  if (!page || !Array.isArray(page.photos) || page.photos.length > 50 ||
      typeof page.has_more !== 'boolean' || typeof page.next_cursor !== 'string' ||
      !/^(0|[1-9][0-9]*)$/.test(page.next_cursor) ||
      (page.photos.length === 0 && (page.has_more || page.next_cursor !== cursor)) ||
      (page.photos.length > 0 && !lacakCursorAfter_(page.next_cursor, cursor))) {
    throw new Error('Respons atau cursor foto tidak valid.');
  }
  page.photos.forEach(photo => {
    if (!photo || !/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(photo.id) ||
        (photo.source_id !== null && (typeof photo.source_id !== 'string' || !photo.source_id)) ||
        ['group_id', 'message_id', 'timestamp'].some(key => typeof photo[key] !== 'string' || !photo[key]) ||
        !['image/jpeg', 'image/png', 'image/webp'].includes(photo.mime_type) ||
        !/^[0-9a-f]{64}$/.test(photo.sha256)) {
      throw new Error('Metadata foto tidak valid.');
    }
  });
  return page;
}

function lacakRequest_(url, options) {
  try { return UrlFetchApp.fetch(url, options); }
  catch (error) { throw new Error('Koneksi foto gagal atau hasil belum pasti. Jalankan ulang.'); }
}

function lacakGoogleRequest_(url, options = {}) {
  options.headers = Object.assign({}, options.headers, {Authorization: 'Bearer ' + ScriptApp.getOAuthToken()});
  options.muteHttpExceptions = true;
  options.followRedirects = false;
  return lacakRequest_(url, options);
}

function lacakDrivePhoto_(config, properties, photo) {
  const key = 'LACAK_FILE_' + photo.id;
  let fileId = properties.getProperty(key);
  if (!fileId) {
    const response = lacakGoogleRequest_('https://www.googleapis.com/drive/v3/files/generateIds?count=1&space=drive&type=files');
    if (response.getResponseCode() !== 200) throw new Error('Google Drive gagal membuat ID file.');
    let generated;
    try { generated = JSON.parse(response.getContentText()); } catch (error) { throw new Error('Respons ID Drive tidak valid.'); }
    if (!generated || !Array.isArray(generated.ids) || generated.ids.length !== 1 || !/^[A-Za-z0-9_-]+$/.test(generated.ids[0])) {
      throw new Error('ID file Drive tidak valid.');
    }
    fileId = generated.ids[0];
    properties.setProperty(key, fileId);
  }
  if (!/^[A-Za-z0-9_-]+$/.test(fileId)) throw new Error('ID file Drive tersimpan tidak valid.');
  const metadataUrl = 'https://www.googleapis.com/drive/v3/files/' + encodeURIComponent(fileId) +
    '?fields=id,name,mimeType,size,md5Checksum,parents,appProperties,trashed';
  const image = lacakRequest_(config.baseUrl + '/v1/sync/photos/' + photo.id + '/content', {
    headers: {Authorization: 'Bearer ' + config.apiKey}, muteHttpExceptions: true, followRedirects: false
  });
  if (image.getResponseCode() !== 200) throw new Error('Pengambilan foto mengembalikan HTTP ' + image.getResponseCode() + '.');
  const bytes = image.getBlob().getBytes();
  const hex = digest => digest.map(value => ('0' + (value & 255).toString(16)).slice(-2)).join('');
  const sha = hex(Utilities.computeDigest(Utilities.DigestAlgorithm.SHA_256, bytes));
  const md5 = hex(Utilities.computeDigest(Utilities.DigestAlgorithm.MD5, bytes));
  if (sha !== photo.sha256) throw new Error('Checksum foto dari backend tidak sesuai.');
  let existing = lacakGoogleRequest_(metadataUrl);
  if (existing.getResponseCode() === 404) {
    const metadata = {id: fileId, name: 'LACAK-' + photo.id, mimeType: photo.mime_type, parents: [config.folderId],
      appProperties: {lacak_photo_id: photo.id, lacak_sha256: photo.sha256}};
    const start = lacakGoogleRequest_('https://www.googleapis.com/upload/drive/v3/files?uploadType=resumable', {
      method: 'post', contentType: 'application/json',
      headers: {'X-Upload-Content-Type': photo.mime_type, 'X-Upload-Content-Length': String(bytes.length)},
      payload: JSON.stringify(metadata)
    });
    if (start.getResponseCode() !== 200) throw new Error('Google Drive gagal memulai upload: HTTP ' + start.getResponseCode() + '.');
    const location = start.getHeaders().Location || start.getHeaders().location;
    if (typeof location !== 'string' || !location.startsWith('https://www.googleapis.com/upload/drive/')) {
      throw new Error('URL upload Google Drive tidak valid.');
    }
    const uploaded = lacakGoogleRequest_(location, {method: 'put', contentType: photo.mime_type, payload: bytes});
    if (uploaded.getResponseCode() !== 200 && uploaded.getResponseCode() !== 201) {
      throw new Error('Upload foto Drive gagal atau belum pasti: HTTP ' + uploaded.getResponseCode() + '.');
    }
    existing = lacakGoogleRequest_(metadataUrl);
  }
  if (existing.getResponseCode() !== 200) throw new Error('Pemeriksaan foto Drive gagal: HTTP ' + existing.getResponseCode() + '.');
  let meta;
  try { meta = JSON.parse(existing.getContentText()); } catch (error) { throw new Error('Metadata Drive tidak valid.'); }
  if (!meta || meta.id !== fileId || meta.name !== 'LACAK-' + photo.id || meta.mimeType !== photo.mime_type ||
      meta.md5Checksum !== md5 || Number(meta.size) !== bytes.length ||
      meta.trashed || !Array.isArray(meta.parents) || !meta.parents.includes(config.folderId) ||
      !meta.appProperties || meta.appProperties.lacak_photo_id !== photo.id || meta.appProperties.lacak_sha256 !== photo.sha256) {
    throw new Error('File Drive tidak sesuai dengan foto backend.');
  }
  return fileId;
}
