#!/usr/bin/env python3
import os
import sqlite3
import struct
from datetime import datetime

def parse_string(data, pos):
    if pos >= len(data):
        return '', pos
    tag = data[pos]
    if tag != 0x10:
        return '', pos
    pos += 1
    length_bytes = data[pos:pos+4]
    length = struct.unpack('<I', length_bytes)[0]
    pos += 4
    is_utf8 = bool(length & 0x80000000)
    real_length = length & 0x7fffffff
    if is_utf8:
        val = data[pos:pos+real_length].decode('utf-8', errors='replace')
        pos += real_length
    else:
        val = data[pos:pos+real_length*2].decode('utf-16-le', errors='replace')
        pos += real_length*2
    return val, pos

def parse_record(data):
    res = {}
    
    # Extract ID
    id_pos = data.find(b'id\x10')
    if id_pos != -1:
        val, _ = parse_string(data, id_pos + 2)
        res['id'] = val
        
    # Extract Title
    title_pos = data.find(b'title\x10')
    if title_pos != -1:
        val, _ = parse_string(data, title_pos + 5)
        res['title'] = val
        
    # Extract CreatedAt
    created_pos = data.find(b'createdAt\n')
    if created_pos != -1:
        pos = created_pos + 10
        val = struct.unpack('<d', data[pos:pos+8])[0]
        res['createdAt'] = val
        
    # Extract Tags
    tags_pos = data.find(b'tags\x01')
    if tags_pos != -1:
        tags = []
        pos = tags_pos + 5
        pos += 8 # Skip array header
        while pos < len(data):
            if data[pos:pos+8] == b'\xff\xff\xff\xff\xff\xff\xff\xff':
                break
            val, pos = parse_string(data, pos)
            tags.append(val)
            if pos < len(data) and data[pos:pos+8] != b'\xff\xff\xff\xff\xff\xff\xff\xff':
                pos += 4 # Skip index marker
        res['tags'] = tags
        
    return res

def main():
    storage_dir = os.path.expanduser('~/.local/share/kids-theater/storage')
    if not os.path.exists(storage_dir):
        print(f"Error: Storage directory {storage_dir} not found.")
        return

    db_files = []
    for root, dirs, files in os.walk(storage_dir):
        for file in files:
            if file == 'IndexedDB.sqlite3':
                db_files.append(os.path.join(root, file))

    if not db_files:
        print("IndexedDB.sqlite3 file not found.")
        return

    # Print the details of found databases
    for db_path in db_files:
        print(f"Database: {db_path}")
        print("-" * 80)
        try:
            conn = sqlite3.connect(db_path)
            conn.create_collation('IDBKEY', lambda a, b: 0)
            cursor = conn.cursor()
            cursor.execute('SELECT recordID, value FROM Records')
            rows = cursor.fetchall()
            if not rows:
                print("No records found in this database.")
                continue

            # Print header
            print(f"{'ID':<15} | {'Title':<30} | {'Tags':<25} | {'Created At'}")
            print("-" * 80)
            for r_id, val in rows:
                parsed = parse_record(val)
                video_id = parsed.get('id', 'N/A')
                title = parsed.get('title', 'N/A')
                tags = ", ".join(parsed.get('tags', []))
                
                created_ts = parsed.get('createdAt')
                if created_ts:
                    created_dt = datetime.fromtimestamp(created_ts / 1000.0)
                    created_str = created_dt.strftime('%Y-%m-%d %H:%M:%S')
                else:
                    created_str = 'N/A'

                # Limit title width for display
                if len(title) > 28:
                    title = title[:25] + "..."
                
                print(f"{video_id:<15} | {title:<30} | {tags:<25} | {created_str}")
            print("-" * 80)
        except Exception as e:
            print(f"Failed to read database: {e}")

if __name__ == '__main__':
    main()
