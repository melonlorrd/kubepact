($plan | split("\n") | map(select(length>0) | split(" "))) as $cases |
$data[0] as $seen |
if ($seen | map(.case) | sort) != ($cases | map(.[0]) | sort) or ($cases|length)==0
then error("incomplete or duplicate observations") else . end |
[$cases[] as [$id,$assertion,$verdict,$reason,$expected] |
  $seen[] | select(.case==$id) |
  {case:$id, assertion:$assertion, predicted:$verdict, reason:$reason, observed:.outcome,
   result:(if .outcome=="inconclusive" then "inconclusive"
           elif $id=="unprobed" and $verdict=="unknown" and $expected=="timing-dependent" and
                (.outcome=="acquired" or .outcome=="contended") then "unresolved"
           elif .outcome!=$expected or $expected=="timing-dependent" then "mismatch"
           elif $verdict=="unknown" then "warning-observed"
           else "match" end)}] as $rows |
{toolCommit:$commit,tested:$node,skipped:["linux/amd64"],rows:$rows,
 gate:all($rows[]; .result=="match" or .result=="warning-observed" or .result=="unresolved")}
