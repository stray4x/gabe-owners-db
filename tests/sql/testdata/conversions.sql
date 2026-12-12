-- Assignment casts and text input, as PostgreSQL does them.
create table c (n int, s text, b bool, f float);
insert into c (n) values (2.5), (-2.5), (3.49), (1e3), (' 7 ');
select n from c;
insert into c (n) values (1e19);
insert into c (s) values (42), (1.5), (true), (false);
select s from c where s is not null;
insert into c (b) values ('yes'), ('of'), ('TR'), ('1'), (' f ');
select b from c where b is not null;
insert into c (b) values ('o');
insert into c (n) values ('2.5');
insert into c (n) values ('99999999999999999999');
insert into c (f) values ('1e-400');
insert into c (f) values ('1e400');
insert into c (f) values ('1_000');
insert into c (n) values ('1_000');
insert into c (n) values ('0x10');
insert into c (f) values ('0x1p-2');
select n, f from c where n > 100 or f is not null;
