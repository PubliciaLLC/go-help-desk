-- A second HESK database ("hesk2") with 40 plain tickets, for the live crash/resume and rate-limit tests.
-- Same schema as `hesk` (copied with CREATE TABLE ... LIKE). Needs fixtures.sql loaded first.
-- Every ticket: requester jane@t.test (has an account, so no 40/hour guest limit), category Hardware (2),
-- 2 replies and 1 note, and a status from 0..5. About 6 write calls a ticket.
SET NAMES utf8mb4;
CREATE DATABASE IF NOT EXISTS hesk2 DEFAULT CHARACTER SET utf8mb3;
USE hesk2;
CREATE TABLE hesk_users LIKE hesk.hesk_users;
CREATE TABLE hesk_categories LIKE hesk.hesk_categories;
CREATE TABLE hesk_custom_statuses LIKE hesk.hesk_custom_statuses;
CREATE TABLE hesk_custom_priorities LIKE hesk.hesk_custom_priorities;
CREATE TABLE hesk_custom_fields LIKE hesk.hesk_custom_fields;
CREATE TABLE hesk_customers LIKE hesk.hesk_customers;
CREATE TABLE hesk_ticket_to_customer LIKE hesk.hesk_ticket_to_customer;
CREATE TABLE hesk_ticket_to_collaborator LIKE hesk.hesk_ticket_to_collaborator;
CREATE TABLE hesk_linked_tickets LIKE hesk.hesk_linked_tickets;
CREATE TABLE hesk_tickets LIKE hesk.hesk_tickets;
CREATE TABLE hesk_replies LIKE hesk.hesk_replies;
CREATE TABLE hesk_notes LIKE hesk.hesk_notes;
CREATE TABLE hesk_attachments LIKE hesk.hesk_attachments;
INSERT INTO hesk_users SELECT * FROM hesk.hesk_users;
INSERT INTO hesk_categories SELECT * FROM hesk.hesk_categories;

INSERT INTO hesk_tickets (id, trackid, u_name, u_email, category, priority, subject, message, dt, lastchange,
  closedat, status, owner, openedby, time_worked, archive, locked, attachments, merged, history, due_date)
SELECT 1000 + seq, CONCAT('BAT-', LPAD(seq, 4, '0'), '-XYZ'), 'Jane Doe', 'jane@t.test', 2, seq % 4,
  CONCAT('Batch ticket ', seq), CONCAT('Batch message ', seq, '<br />second line'),
  TIMESTAMPADD(MINUTE, seq, '2019-05-01 08:00:00'), TIMESTAMPADD(MINUTE, seq, '2019-05-01 09:00:00'),
  NULL, seq % 6, IF(seq % 2 = 0, 4, 0), 0, '00:00:00', '0', '0', NULL, NULL, NULL, NULL
FROM seq_1_to_40;

INSERT INTO hesk_replies (id, replyto, message, dt, attachments, staffid, customer_id, rating)
SELECT 30000 + seq, 1000 + seq, CONCAT('Customer reply to batch ', seq), TIMESTAMPADD(MINUTE, seq, '2019-05-01 08:10:00'), NULL, 0, NULL, NULL FROM seq_1_to_40;
INSERT INTO hesk_replies (id, replyto, message, dt, attachments, staffid, customer_id, rating)
SELECT 40000 + seq, 1000 + seq, CONCAT('Staff reply to batch ', seq), TIMESTAMPADD(MINUTE, seq, '2019-05-01 08:20:00'), NULL, 4, NULL, NULL FROM seq_1_to_40;
INSERT INTO hesk_notes (id, ticket, who, dt, message, attachments)
SELECT 50000 + seq, 1000 + seq, 4, TIMESTAMPADD(MINUTE, seq, '2019-05-01 08:30:00'), CONCAT('Note on batch ', seq), NULL FROM seq_1_to_40;

-- Three tickets dated 2018, so the batch runs (--since 2019-01-01) skip them: two for the back-off test
-- (test/mock-ghd.php) and a third with one attachment, for the scanner-unavailable test.
INSERT INTO hesk_tickets (id, trackid, u_name, u_email, category, priority, subject, message, dt, lastchange,
  closedat, status, owner, openedby, time_worked, archive, locked, attachments, merged, history, due_date) VALUES
(3001, 'BOF-0001-XYZ', 'Jane Doe', 'jane@t.test', 2, 2, 'Back-off one', 'First back-off ticket', '2018-06-01 08:00:00', '2018-06-01 09:00:00', NULL, 0, 0, 0, '00:00:00', '0', '0', NULL, NULL, NULL, NULL),
(3002, 'BOF-0002-XYZ', 'Jane Doe', 'jane@t.test', 2, 2, 'Back-off two', 'Second back-off ticket', '2018-06-01 08:05:00', '2018-06-01 09:05:00', NULL, 0, 0, 0, '00:00:00', '0', '0', NULL, NULL, NULL, NULL),
(3003, 'BOF-0003-XYZ', 'Jane Doe', 'jane@t.test', 2, 2, 'Scanner test', 'Ticket with one file', '2018-06-01 08:10:00', '2018-06-01 09:10:00', NULL, 0, 0, 0, '00:00:00', '0', '0', '1#b.txt,', NULL, NULL, NULL);
INSERT INTO hesk_attachments (att_id, ticket_id, saved_name, real_name, size, type) VALUES (1, 'BOF-0003-XYZ', 'b2.txt', 'b.txt', 11, '0');
