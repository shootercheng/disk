# dev/null
```bash
$ ./bin/go-disk -m clean -o /home/scd/scan.txt < /dev/null
Starting file cleanup task, scan result file path: /home/scd/scan.txt
Confirm delete File: /home/scd/Downloads/Test//sub2/sub2-2/1.txt? Y(yes) N(no) Q(quit): 
Illegal input:[EOF]
```
# printf "Y"
```bash
$ printf "Y\n" | ./bin/go-disk -m clean -o /home/scd/scan.txt 
Starting file cleanup task, scan result file path: /home/scd/scan.txt
Confirm delete File: /home/scd/Downloads/Test//sub1/1.txt? Y(yes) N(no) Q(quit): 
Illegal input:[EOF]
The file [/home/scd/Downloads/Test//sub1/1.txt] does not exist
```
# printf "N\nN\nQ"
```bash
$ printf "N\nN\nQ" | ./bin/go-disk -m clean -o /home/scd/scan.txt 
Starting file cleanup task, scan result file path: /home/scd/scan.txt
Confirm delete File: /home/scd/Downloads/Test//sub2/1.txt? Y(yes) N(no) Q(quit): Confirm delete File: /home/scd/Downloads/Test//sub2/sub2-2/1.txt? Y(yes) N(no) Q(quit): Confirm delete File: /home/scd/code/java/Main.java? Y(yes) N(no) Q(quit): 
Illegal input:[EOF]
```