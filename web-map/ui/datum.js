// The trip places service stores WGS84. Mirror internal/geo/china.go only at the AMap display boundary.
export function displayPosition(lng,lat){
 if(lng<72.004||lng>137.8347||lat<0.8293||lat>55.8271)return [lng,lat];
 const pi=Math.PI,sin=Math.sin,x=lng-105,y=lat-35,root=Math.sqrt(Math.abs(x)),rad=lat*pi/180,e=.00669342162296594323,a=6378245,m=1-e*sin(rad)**2;
 const common=(20*sin(6*x*pi)+20*sin(2*x*pi))*2/3;
 const dy=-100+2*x+3*y+.2*y*y+.1*x*y+.2*root+common+(20*sin(y*pi)+40*sin(y*pi/3)+160*sin(y*pi/12)+320*sin(y*pi/30))*2/3;
 const dx=300+x+2*y+.1*x*x+.1*x*y+.1*root+common+(20*sin(x*pi)+40*sin(x*pi/3)+150*sin(x*pi/12)+300*sin(x*pi/30))*2/3;
 return [lng+dx*180/(a/Math.sqrt(m)*Math.cos(rad)*pi),lat+dy*180/(a*(1-e)/(m*Math.sqrt(m))*pi)];
}
