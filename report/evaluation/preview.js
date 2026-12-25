const fs=require('fs')
let out=String.raw
let tex=out`\documentclass{article}
\usepackage[paperwidth=440pt,paperheight=480pt,margin=0pt]{geometry}
\usepackage{xcolor,pict2e}
\pagestyle{empty}
\definecolor{ink}{HTML}{172D44}
\definecolor{muted}{HTML}{475E72}
\definecolor{teal}{HTML}{00766F}
\definecolor{rust}{HTML}{B44A20}
\definecolor{grid}{HTML}{D6E1E6}
\definecolor{light}{HTML}{EFF5F7}
\begin{document}
\sffamily\setlength{\parindent}{0pt}
`
for(const [id,file,title,unit,top,ticks] of [[2,'throughput','Impact of Pipelining','Execution throughput (tx/block)',560,[0,128,256,384,512]],[3,'latency','Impact of Early Termination','Execution latency from ordering to execution (blocks)',20,[0,4,8,12,16,20]]]){
const rows=fs.readFileSync(file+'.tex','utf8').split('\n').filter(x=>/^\d/.test(x)).map(x=>x.split('\\')[0].split('&').map(Number))
if(rows.length!==5||rows.some(r=>r.length!==3||!r.every(Number.isFinite)))throw Error('invalid table')
const feature=id===2?'Pipelining':'Early Termination'
const labels=['Without '+feature,'With '+feature]
const put=(x,y,s)=>tex+=out`\put(${x},${480-y}){${s}}%`+'\n'
const label=(x,y,s,size=10,color='ink',pos='l')=>put(x,y,out`\makebox(0,0)[${pos}]{\color{${color}}\fontsize{${size}}{${size+2}}\selectfont ${s}}`)
const line=(x,y,u,v,color='grid',width=.55)=>tex+=out`{\color{${color}}\linethickness{${width}pt}\Line(${x},${480-y})(${u},${480-v})}%`+'\n'
tex+=out`\noindent\begin{picture}(440,475)(0,5)%`+'\n'
label(24,21,'MEVless  /  FIGURE '+id,9,'teal')
label(24,44,'\\textbf{'+title+'}',17)
label(24,66,unit,10,'muted')
const X=i=>59+i*84,Y=v=>244-v/top*143
for(const v of ticks){line(54,Y(v),402,Y(v));label(46,Y(v),v,9,'muted','r')}
rows.forEach((r,i)=>label(X(i),257,r[0],9,'muted','c'))
label(228,274,'Revelation Window $\\ell$ (blocks, log scale)',9,'muted','c')
for(let j=0;j<2;j++){
 const col=j?'teal':'rust',k=j+1
 const mark=(x,y)=>put(x,y,j?out`\color{teal}\circle*{5.6}`:out`\color{rust}\makebox(0,0){\rule{5pt}{5pt}}`)
 for(let i=1;i<5;i++)line(X(i-1),Y(rows[i-1][k]),X(i),Y(rows[i][k]),col,1.6)
 rows.forEach((r,i)=>mark(X(i),Y(r[k])))
 mark(32+j*178,85)
 label(40+j*178,85,labels[j],10,col)
}
line(24,291,416,291,'ink',.8)
const cols=[72,204,350]
;['$\\ell$ (blocks)',...labels].forEach((v,i)=>label(cols[i],304,'\\textbf{'+v+'}',10,'ink','c'))
rows.forEach((r,i)=>{
 let y=325+i*18
 if(i%2===0)put(24,y+9,out`\color{light}\rule{392pt}{18pt}`)
 r.forEach((v,j)=>label(cols[j],y,j?v.toFixed(id===2?2:0):v,10,j===2?'teal':j===1?'rust':'ink','c'))
})
line(24,409,416,409,'ink')
label(24,425,id===2?'Early termination is disabled in both configurations.':'Pipelining is enabled in both configurations.',9,'muted')
label(24,441,'512 transactions per batch. Finality delay: 1 block. Keys arrive at first eligibility.',9,'muted')
label(24,457,'36 warm-up blocks and 180 measured blocks per configuration.',8.5,'muted')
tex+='\\end{picture}\\newpage\n'
}
fs.writeFileSync('figures.tex',tex+'\\end{document}\n')
