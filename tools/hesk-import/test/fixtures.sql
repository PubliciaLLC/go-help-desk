-- HESK 3.6-shaped schema (prefix hesk_) and fixture rows for hesk-import.
-- Mirrors the owner's real schema (hesk-real-schema.md): u_name/u_email on tickets,
-- requesters through hesk_ticket_to_customer + hesk_customers, flat categories,
-- custom statuses and priorities, MyISAM, utf8mb3. Trimmed to the columns the importer reads
-- (plus a few the HESK install has, to prove the column tolerance works).
-- Loaded by the MariaDB container at start, or by test/run-offline.sh.

CREATE DATABASE IF NOT EXISTS hesk DEFAULT CHARACTER SET utf8mb3;
USE hesk;

DROP TABLE IF EXISTS hesk_attachments, hesk_notes, hesk_replies, hesk_tickets,
    hesk_ticket_to_customer, hesk_ticket_to_collaborator, hesk_linked_tickets, hesk_customers,
    hesk_users, hesk_categories, hesk_custom_statuses, hesk_custom_priorities, hesk_custom_fields;

CREATE TABLE hesk_users (
  id smallint(5) unsigned NOT NULL AUTO_INCREMENT,
  user varchar(20) NOT NULL DEFAULT '',
  pass varchar(255) NOT NULL DEFAULT '',
  isadmin enum('0','1') NOT NULL DEFAULT '0',
  active enum('0','1') NOT NULL DEFAULT '1',
  name varchar(255) NOT NULL DEFAULT '',
  email varchar(255) NOT NULL DEFAULT '',
  PRIMARY KEY (id)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_categories (
  id smallint(5) unsigned NOT NULL AUTO_INCREMENT,
  name varchar(255) NOT NULL DEFAULT '',
  cat_order smallint(5) unsigned NOT NULL DEFAULT 0,
  type enum('0','1') NOT NULL DEFAULT '0',
  PRIMARY KEY (id)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_custom_statuses (
  id tinyint(3) unsigned NOT NULL,
  name text NOT NULL,
  PRIMARY KEY (id)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_custom_priorities (
  id tinyint(3) unsigned NOT NULL,
  name text NOT NULL,
  PRIMARY KEY (id)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_custom_fields (
  id tinyint(3) unsigned NOT NULL,
  `use` enum('0','1','2') NOT NULL DEFAULT '0',
  place tinyint(3) unsigned NOT NULL DEFAULT 0,
  type varchar(20) NOT NULL DEFAULT 'text',
  req enum('0','1','2') NOT NULL DEFAULT '0',
  category text NOT NULL,
  name text NOT NULL,
  value text NOT NULL,
  `order` smallint(5) unsigned NOT NULL DEFAULT 0,
  PRIMARY KEY (id)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_customers (
  id mediumint(8) unsigned NOT NULL AUTO_INCREMENT,
  name varchar(255) NOT NULL DEFAULT '',
  email varchar(255) NOT NULL DEFAULT '',
  language varchar(30) NOT NULL DEFAULT 'English',
  verified enum('0','1') NOT NULL DEFAULT '0',
  PRIMARY KEY (id),
  KEY email (email)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_ticket_to_customer (
  id mediumint(8) unsigned NOT NULL AUTO_INCREMENT,
  ticket_id mediumint(8) unsigned NOT NULL,
  customer_id mediumint(8) unsigned NOT NULL,
  customer_type varchar(9) NOT NULL DEFAULT 'REQUESTER',
  PRIMARY KEY (id),
  KEY ticket_id (ticket_id)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_ticket_to_collaborator (
  id mediumint(8) unsigned NOT NULL AUTO_INCREMENT,
  ticket_id mediumint(8) unsigned NOT NULL,
  user_id smallint(5) unsigned NOT NULL,
  PRIMARY KEY (id),
  KEY ticket_id (ticket_id)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_linked_tickets (
  id mediumint(8) unsigned NOT NULL AUTO_INCREMENT,
  ticket_id1 mediumint(8) unsigned NOT NULL,
  ticket_id2 mediumint(8) unsigned NOT NULL,
  PRIMARY KEY (id)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_tickets (
  id mediumint(8) unsigned NOT NULL AUTO_INCREMENT,
  trackid varchar(13) NOT NULL DEFAULT '',
  u_name varchar(255) NOT NULL DEFAULT '',
  u_email varchar(1000) NOT NULL DEFAULT '',
  category smallint(5) unsigned NOT NULL DEFAULT 1,
  priority tinyint(3) unsigned NOT NULL DEFAULT 3,
  subject varchar(255) NOT NULL DEFAULT '',
  message mediumtext NOT NULL,
  message_html mediumtext NULL,
  dt datetime NOT NULL,
  lastchange datetime NOT NULL,
  firstreply datetime NULL,
  closedat datetime NULL,
  closedby smallint(5) unsigned NULL,
  status tinyint(3) unsigned NOT NULL DEFAULT 0,
  openedby smallint(5) unsigned NOT NULL DEFAULT 0,
  owner smallint(5) unsigned NOT NULL DEFAULT 0,
  assignedby smallint(5) unsigned NOT NULL DEFAULT 0,
  time_worked time NOT NULL DEFAULT '00:00:00',
  archive enum('0','1') NOT NULL DEFAULT '0',
  locked enum('0','1') NOT NULL DEFAULT '0',
  attachments mediumtext NULL,
  merged mediumtext NULL,
  history mediumtext NULL,
  due_date datetime NULL,
  custom1 mediumtext NULL,
  custom2 mediumtext NULL,
  custom3 mediumtext NULL,
  replies smallint(5) unsigned NOT NULL DEFAULT 0,
  staffreplies smallint(5) unsigned NOT NULL DEFAULT 0,
  PRIMARY KEY (id),
  UNIQUE KEY trackid (trackid),
  KEY category (category),
  KEY status (status),
  KEY owner (owner),
  KEY dt (dt)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_replies (
  id mediumint(8) unsigned NOT NULL AUTO_INCREMENT,
  replyto mediumint(8) unsigned NOT NULL DEFAULT 0,
  message mediumtext NOT NULL,
  message_html mediumtext NULL,
  dt datetime NOT NULL,
  attachments mediumtext NULL,
  staffid smallint(5) unsigned NOT NULL DEFAULT 0,
  customer_id mediumint(8) unsigned NULL,
  rating enum('1','5') NULL,
  `read` enum('0','1') NOT NULL DEFAULT '0',
  PRIMARY KEY (id),
  KEY replyto (replyto)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_notes (
  id mediumint(8) unsigned NOT NULL AUTO_INCREMENT,
  ticket mediumint(8) unsigned NOT NULL DEFAULT 0,
  who smallint(5) unsigned NOT NULL DEFAULT 0,
  dt datetime NOT NULL,
  message mediumtext NOT NULL,
  attachments mediumtext NULL,
  PRIMARY KEY (id),
  KEY ticket (ticket)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

CREATE TABLE hesk_attachments (
  att_id mediumint(8) unsigned NOT NULL AUTO_INCREMENT,
  ticket_id varchar(13) NOT NULL DEFAULT '',
  saved_name varchar(255) NOT NULL DEFAULT '',
  real_name varchar(255) NOT NULL DEFAULT '',
  size int(10) unsigned NOT NULL DEFAULT 0,
  type enum('0','1') NOT NULL DEFAULT '0',
  PRIMARY KEY (att_id),
  KEY ticket_id (ticket_id)
) ENGINE=MyISAM DEFAULT CHARSET=utf8mb3;

-- Users. 'pass' is a placeholder: the importer never reads it.
INSERT INTO hesk_users (id, user, pass, isadmin, active, name, email) VALUES
  (4, 'bob', 'x', '0', '1', 'Bob Smith', 'bob@t.test'),
  (5, 'alice', 'x', '0', '1', 'Alice Ops', 'alice@t.test'),
  (9, 'old', 'x', '1', '1', 'Old Admin', 'old@t.test');

-- Categories are flat in HESK 3.6.
INSERT INTO hesk_categories (id, name, cat_order, type) VALUES
  (2, 'Hardware', 1, '0'),
  (3, 'Printers', 2, '0'),
  (4, 'Software', 3, '0'),
  (7, 'Legacy', 4, '0');

INSERT INTO hesk_custom_statuses (id, name) VALUES
  (6, '{"English":"Duplicate","Slovenian":"Duplikat"}');

INSERT INTO hesk_custom_priorities (id, name) VALUES
  (4, '{"English":"Urgent"}');

INSERT INTO hesk_custom_fields (id, `use`, place, type, req, category, name, value, `order`) VALUES
  (1, '1', 0, 'text', '0', '', '{"English":"Asset tag"}', '', 1),
  (2, '1', 1, 'date', '0', '', '{"English":"Warranty until"}', '', 2),
  (3, '0', 2, 'text', '0', '', '{"English":"Internal code (off)"}', '', 3);

-- Customers (accounts-less requesters are rows here too; the importer checks GHD, not HESK).
INSERT INTO hesk_customers (id, name, email, language, verified) VALUES
  (1, 'Jane Doe', 'jane@t.test', 'English', '1'),
  (2, 'Boss Person', 'boss@t.test', 'English', '1'),
  (3, 'Esc Alator', 'esc@t.test', 'English', '1');

-- T1 requester is Jane (REQUESTER), Boss is an extra recipient. T4 requester is Esc (REQUESTER).
-- T2 has no link row: the fallback reads u_email (two addresses).
INSERT INTO hesk_ticket_to_customer (ticket_id, customer_id, customer_type) VALUES
  (1, 1, 'REQUESTER'),
  (1, 2, 'FOLLOWER'),
  (4, 3, 'REQUESTER');

INSERT INTO hesk_ticket_to_collaborator (ticket_id, user_id) VALUES (1, 5);
INSERT INTO hesk_linked_tickets (ticket_id1, ticket_id2) VALUES (1, 7);

-- Tickets. T1 is the full case; T2 guest with two addresses; T3 resolved, archived, locked,
-- owner with no GHD account; T4 custom status; T5 category with no GHD match; T6 empty subject,
-- bad address, 60 KB message; T7 attachments; T8 custom priority; T9 older than --since; T10 rated reply.
INSERT INTO hesk_tickets (id, trackid, u_name, u_email, category, priority, subject, message, dt, lastchange,
  closedat, status, owner, openedby, time_worked, archive, locked, attachments, merged, history, due_date,
  custom1, custom2, custom3) VALUES
(1, 'Y8Z-PHV-7RW1', 'Jane Doe', 'jane@t.test', 2, 0, 'Printer jams on tray 2',
  'Printer jams on tray 2 &amp; tray 3.<br />Please help.', '2019-03-04 14:22:05', '2019-03-06 10:00:00',
  NULL, 0, 4, 0, '00:00:00', '0', '0', '', NULL, 'Opened<br />Assigned to Bob', NULL,
  'ASSET-12', '1551657600', NULL),
(2, 'ABC-DEF-1234', 'New Person', 'new@x.test,cc@x.test', 4, 2, 'Cannot log in',
  'Please help me log in.<br />Thanks.', '2019-03-10 08:00:00', '2019-03-10 08:00:00',
  NULL, 1, 0, 0, '00:00:00', '0', '0', NULL, NULL, NULL, NULL, NULL, NULL, NULL),
(3, 'QWE-RTY-5678', 'Old Customer', 'buyer@t.test', 2, 1, 'Scanner broken',
  'Scanner is broken.', '2019-03-01 09:00:00', '2019-03-06 10:00:00',
  '2019-03-06 10:00:00', 3, 9, 0, '01:30:00', '1', '1', NULL, '#AAA-BBB-CCC1#', 'Opened<br />Resolved', NULL,
  '12345', NULL, NULL),
(4, 'ZXC-VBN-2468', 'Esc Alator', 'esc@t.test', 4, 1, 'Escalated question',
  'Escalating this one.', '2019-03-12 10:00:00', '2019-03-12 10:00:00',
  NULL, 6, 0, 0, '00:00:00', '0', '0', NULL, NULL, NULL, NULL, NULL, NULL, NULL),
(5, 'LKJ-HGF-1357', 'Legacy Person', 'legacy@t.test', 7, 2, 'Old system question',
  'Question about the legacy system.', '2019-03-13 10:00:00', '2019-03-13 10:00:00',
  NULL, 2, 4, 0, '00:00:00', '0', '0', NULL, NULL, NULL, NULL, NULL, NULL, NULL),
(6, 'POI-UYT-9753', '', 'not an email', 4, 2, '',
  CONCAT(REPEAT('Line of text with &amp; ampersand and <a href="https://example.test/x">https://example.test/x</a> more<br />', 1000), 'end of message'),
  '2019-03-14 10:00:00', '2019-03-14 10:00:00', NULL, 0, 0, 0, '00:00:00', '0', '0', NULL, NULL, NULL, NULL, NULL, NULL, NULL),
(7, 'MNB-VCX-8642', 'Attach Test', 'att@t.test', 3, 3, 'Attachments',
  'Files are attached.', '2019-03-15 10:00:00', '2019-03-15 10:00:00', NULL, 1, 0, 0, '00:00:00', '0', '0',
  '1#a.pdf,4#evil.exe,5#missing.doc,', NULL, NULL, NULL, NULL, NULL, NULL),
(8, 'QAZ-WSX-1122', 'X Person', 'x@t.test', 4, 4, 'Urgent thing',
  'Custom priority 4 is Urgent.', '2019-03-16 10:00:00', '2019-03-16 10:00:00', NULL, 4, 0, 0, '00:00:00', '0', '0',
  NULL, NULL, NULL, NULL, NULL, NULL, NULL),
(9, 'EDC-RFV-3344', 'Old Ticket', 'old9@t.test', 4, 2, 'Ancient ticket',
  'Before the --since date.', '2018-01-05 10:00:00', '2018-01-05 10:00:00', NULL, 0, 0, 0, '00:00:00', '0', '0',
  NULL, NULL, NULL, NULL, NULL, NULL, NULL),
(10, 'TGB-YHN-5566', 'Rate Person', 'rate@t.test', 4, 2, 'Rated reply',
  'Rated reply thread.', '2019-03-17 10:00:00', '2019-03-17 10:00:00', NULL, 2, 0, 0, '00:00:00', '0', '0',
  NULL, NULL, NULL, NULL, NULL, NULL, NULL);

-- Replies. 4567 is a customer reply (customer_id 1, no staffid); 4568 staff; 4600 on T7 with a file;
-- 4700 on T10 rated 5.
INSERT INTO hesk_replies (id, replyto, message, dt, attachments, staffid, customer_id, rating) VALUES
  (4567, 1, 'Thanks, tray 2 is still jamming.', '2019-03-05 09:10:00', NULL, 0, 1, NULL),
  (4568, 1, 'Please try again &amp; tell us.', '2019-03-05 11:00:00', NULL, 4, NULL, NULL),
  (4600, 7, 'Reply with a file.', '2019-03-15 12:00:00', '2#b.txt,', 4, NULL, NULL),
  (4700, 10, 'Thanks for the quick help.', '2019-03-17 12:00:00', NULL, 4, NULL, '5');

INSERT INTO hesk_notes (id, ticket, who, dt, message, attachments) VALUES
  (89, 1, 4, '2019-03-05 12:00:00', 'Checked the rollers.', NULL),
  (90, 7, 4, '2019-03-15 13:00:00', 'Note with an image.', '3#c.png,');

-- Attachment rows. ticket_id is the TRACKID. 3 is a note file; 6 is referenced by no string (orphan);
-- 5 has a row but no file on disk; 4 is an .exe the server must refuse.
INSERT INTO hesk_attachments (att_id, ticket_id, saved_name, real_name, size, type) VALUES
  (1, 'MNB-VCX-8642', 'a1.pdf', 'a.pdf', 500, '0'),
  (2, 'MNB-VCX-8642', 'b2.txt', 'b.txt', 20, '0'),
  (3, 'MNB-VCX-8642', 'c3.png', 'c.png', 70, '1'),
  (4, 'MNB-VCX-8642', 'd4.exe', 'evil.exe', 2, '0'),
  (5, 'MNB-VCX-8642', 'm5.doc', 'missing.doc', 10, '0'),
  (6, 'MNB-VCX-8642', 'o6.txt', 'orphan.txt', 10, '0');
