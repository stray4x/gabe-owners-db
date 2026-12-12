-- How FLOAT values print, special values, and overflow.
create table f (a float, b float);
insert into f values (0.1, 0.2), (1e15, 1e-5), (123456789012345, 0.0001), (1.5, -2.5), (100, 1e300);
select a, b, a + b, a * b from f;
select a / 3, b * 3 from f where a = 1.5;
insert into f values ('NaN', 'Infinity'), ('-Infinity', '-0'), (1e-310, 5e-324);
select a, b from f;
select a from f where a > 1e300;
select a from f where a = 'NaN';
select a from f where a < 0;
select b * 1e10 from f where a = 100;
select a * a from f where b = 5e-324;
