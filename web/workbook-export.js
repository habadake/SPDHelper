'use strict';

const workbookExportTime = new Intl.DateTimeFormat('sv-SE', {
    timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23'
});

function workbookExportFilename(filename, now = new Date()) {
    const [date, time] = workbookExportTime.format(now).split(' ');
    const title = filename.replace(/\.xlsx$/i, '');
    return title + '_' + date.replaceAll('-', '') + '_' + time.replaceAll(':', '') + '.xlsx';
}

function writeExportWorkbook(book, filename) {
    XLSX.writeFile(book, workbookExportFilename(filename));
}

function downloadExportWorkbook(blob, filename) {
    const link = el('a');
    link.download = workbookExportFilename(filename);
    const url = URL.createObjectURL(blob);
    link.href = url;
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function downloadTableWorkbook(response, filename) {
    downloadExportWorkbook(await response.blob(), filename);
}
