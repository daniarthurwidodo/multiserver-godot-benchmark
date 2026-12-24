import { closeSync, openSync, writeSync } from 'node:fs';

/** Appends JSON lines to a file. Each line goes to the file at once, so a reader sees it in time. */
export class LineWriter {
  #fileDescriptor;

  constructor(filePath) {
    this.#fileDescriptor = openSync(filePath, 'a');
  }

  write(line) {
    writeSync(this.#fileDescriptor, `${JSON.stringify(line)}\n`);
  }

  close() {
    closeSync(this.#fileDescriptor);
  }
}
