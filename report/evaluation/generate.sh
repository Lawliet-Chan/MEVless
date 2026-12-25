#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
export LC_ALL=C
awk -F, 'NR>1 && $2>0 {
 n[$1]++
 for(i=3;i<=5;i++)sum[$1,i]+=$i
 y=($3+$4+$5)/1e6; s[$1]+=y;ss[$1]+=y*y
}
END{
 split("32 128 512 1024 2048",a," ")
 print "\\begin{table}[htbp]\\centering\\small\\setlength{\\tabcolsep}{4pt}"
 print "\\caption{Batch costs for 256-byte payloads. Verification includes revelation signatures and key commitments. Phase means and total mean $\\pm$ sample SD over ten runs.}\\label{tab:mevless-batch}"
 print "\\begin{tabular}{rrrr}\\hline\nBatch size & Verification (ms) & Decryption (ms) & Total (ms) \\\\ \\hline"
 for(j=1;j<=5;j++){
 k=a[j];if(n[k]!=10)exit 1
 m=s[k]/10
 printf "%d & %.3f & %.3f & $%.3f \\pm %.3f$ \\\\\n",k,(sum[k,3]+sum[k,4])/1e7,sum[k,5]/1e7,m,sqrt((ss[k]-10*m*m)/9)
 }
 print "\\hline\\end{tabular}\\end{table}"
}' revelation.csv > batch.tex
awk -F, 'NR>1{n[$1]++; for(i=3;i<=6;i++)s[$1,i]+=$i}
END{
 print "\\begin{table}[htbp]\\centering\\small\\setlength{\\tabcolsep}{4pt}"
 print "\\caption{Mean JSON bytes per transaction over ten samples. CR uses a signed salted commitment and a signed opening. Total includes both phases.}\\label{tab:mevless-comm}"
 print "\\begin{tabular}{rrrrr}\\hline\n & \\multicolumn{2}{c}{Reveal} & \\multicolumn{2}{c}{Total} \\\\\nPayload (B) & CR & MEVless & CR & MEVless \\\\ \\hline"
 for(k=128;k<=8192;k*=2){
 if(n[k]!=10)exit 1
 printf "%d & %.1f & %.1f & %.1f & %.1f \\\\\n",k,s[k,6]/10,s[k,4]/10,(s[k,5]+s[k,6])/10,(s[k,3]+s[k,4])/10
 }
 print "\\hline\\end{tabular}\\end{table}"
}' communication.csv > communication.tex
for metric in throughput latency; do
awk -F, -v metric="$metric" 'NR>1 && $3>36 {
 k=$1 SUBSEP $2; count[k]++; tx[k]+=$5; lag[k]+=$6
}
END{
 split((metric=="throughput"?"seq pipe":"pipe full"),m," ")
 feature=(metric=="throughput"?"Pipelining":"Early Termination")
 fixed=(metric=="throughput"?"Early termination is disabled.":"Pipelining is enabled.")
 print "\\begin{table}[htbp]\\centering\\small\\setlength{\\tabcolsep}{3pt}"
 caption=(metric=="throughput"?"Steady execution rate (transactions per block) under saturated demand.":"Mean ordering-to-execution delay (blocks) for executed transactions.")
 print "\\caption{" caption " Batches contain 512 transactions. All keys arrive at the first eligible block. " fixed "}\\label{tab:mevless-" metric "}"
 print "\\begin{tabular}{rrr}\\hline\nRevelation window (blocks) & Without " feature " & With " feature " \\\\ \\hline"
 for(w=1;w<=16;w*=2){
 printf "%d",w
 for(j=1;j<=2;j++){
 k=w SUBSEP m[j]
 if(count[k]!=180 || tx[k]<=0)exit 1
 printf " & %.2f",(metric=="throughput"?tx[k]/count[k]:lag[k]/tx[k])
 }
 print " \\\\"
 }
 print "\\hline\\end{tabular}\\end{table}"
}' blocks.csv > "$metric.tex"
done
