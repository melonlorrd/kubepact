BEGIN { FS=OFS="\t" }
NR==FNR {
  if (FNR==1) { if ($0!="case\tdeployment\tverdict\treason\texit") exit 3; next }
  if (NF!=5 || $1 in results) exit 3
  if (!(($3=="pass" && $4=="SELECTOR_STABLE" && $5=="0") ||
        ($3=="fail" && $4=="SELECTOR_IMMUTABLE" && $5=="1") ||
        ($3=="unknown" && $4=="SELECTOR_UNRESOLVED" && $5=="0"))) exit 3
  expected[++n]=$1
  results[$1]=$0
  verdict[$1]=$3
  next
}
FNR==1 {
  if ($0!="case\tobserved") exit 3
  print "case","deployment","verdict","reason","exit","observed","result"
  next
}
{
  if (NF!=2 || expected[++observations]!=$1) exit 3
  if ($2=="other-error" || $2=="baseline-error") result="inconclusive"
  else if ($2!="immutable" && $2!="accepted") exit 3
  else if (verdict[$1]=="unknown") result="unknown"
  else if ($2=="immutable") result=(verdict[$1]=="fail"?"TP":"FN")
  else result=(verdict[$1]=="pass"?"TN":"FP")
  print results[$1],$2,result
}
END { if (n==0 || observations!=n) exit 3 }
