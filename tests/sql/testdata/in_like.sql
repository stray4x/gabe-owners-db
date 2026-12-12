-- IN lists with their NULL rule, and LIKE patterns.
create table p (id int, name text);
insert into p values (1, 'Ann'), (2, 'Bob'), (3, 'Anna'), (4, null), (5, '50%'), (6, 'a_b');
select id from p where id in (1, 3, 99);
select id from p where id not in (1, 3);
select id from p where id not in (1, null);
select id from p where id in (2, null);
select id from p where id in ('2', 4.0);
select name from p where name like 'Ann%';
select name from p where name like '_nn_';
select name from p where name not like 'A%';
select name from p where name like '%\%';
select name from p where name like 'a\_b';
select name from p where name like '%';
select id, name in ('Ann', 'Bob'), name like '%n' from p;
select id from p where name like 'a\';
select id from p where name in (1, 2);
select id from p where id like '1%';
