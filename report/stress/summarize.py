import csv,statistics as s,math
groups={}
for row in list(csv.reader(open('runs.csv')))[1:]:
 groups.setdefault(tuple(row[:6]),[]).append(list(map(float,row[10:])))
assert len(groups)==130
with open('summary.csv','w') as f:
 out=csv.writer(f)
 out.writerow('kind window hold_pct beta_pct capacity gas'.split()+[x+y for x in 'expired_pct mean_delay p95_delay early_pct tx_block queue_delay'.split() for y in ('','_ci95_half')])
 for k,v in groups.items():
  assert len(v)==10
  vals=[z for col in zip(*v) for z in (s.mean(col),2.262*s.stdev(col)/math.sqrt(10))]
  out.writerow(list(k)+[round(x,8) for x in vals])
  if k[0]=='hold' and k[1]=='8':print(k[2],k[-1],*[round(x,4) for x in vals[2::2]])
  if k[0]=='congestion' and k[4] in ['512','640','768','1024','1536','2048','4096']: print(k[3],k[4],*[round(x,5) for x in vals[:2]],round(vals[8],3))
